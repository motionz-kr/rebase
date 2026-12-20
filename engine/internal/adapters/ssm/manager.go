// Package ssm owns local AWS CLI / Session Manager process lifecycles.
package ssm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/smlee/database-local-engine/engine/internal/adapters/procgroup"
	"github.com/smlee/database-local-engine/engine/internal/domain"
	"github.com/smlee/database-local-engine/engine/internal/ports"
)

type entry struct {
	profileID string
	ready     chan struct{}
	cancel    context.CancelFunc
	session   *session
	err       error
}
type session struct {
	// cmd is the supervisor on unix and the AWS CLI itself where there is none.
	cmd *exec.Cmd
	// control is the write end of the supervisor's liveness pipe; closing it asks
	// the supervisor to tear down the CLI's process group. Nil without a supervisor.
	control *os.File
	// outReader is the read end of the supervisor's output pipe, copied into output by
	// the session's own goroutine (nil when the process output is copied by exec).
	outReader *os.File
	// done closes when the process is reaped and its output fully handled.
	done chan struct{}
	// mu serialises reaping with signalling by PID/PGID: the fallback may signal the
	// supervisor's group only while it has not been reaped, never after.
	mu     sync.Mutex
	reaped bool
	// killGroup and beforeFallback are test seams; nil means the default behaviour.
	killGroup       func(*exec.Cmd)
	beforeFallback  func()
	output          *sessionOutput
	endpoint        ports.ConnectionEndpoint
	once            sync.Once
	terminateRemote func(string)
}

// alive is false once the tunnel must no longer be handed out: the process was
// reaped, or the supervisor reported that the CLI ended, or the plugin announced the
// session is over (AWS ended it) even though teardown is still in progress.
func (s *session) alive() bool {
	select {
	case <-s.done:
		return false
	default:
		return !s.output.ended()
	}
}

// forceKillGroup SIGKILLs the supervisor's group, but only while the supervisor has
// not been reaped. Reaping happens under the same mutex, so a recycled PGID can
// never be signalled.
func (s *session) forceKillGroup() {
	if s.beforeFallback != nil {
		s.beforeFallback()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reaped {
		return
	}
	if s.killGroup != nil {
		s.killGroup(s.cmd)
		return
	}
	procgroup.Kill(s.cmd)
}

func (s *session) isReaped() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.reaped }

func (s *session) stop() {
	s.once.Do(func() {
		if s.control != nil {
			// The supervisor owns the CLI's process group: closing the pipe makes it
			// stop the CLI and any plugin that outlives it, then exit.
			_ = s.control.Close()
			select {
			case <-s.done:
			case <-time.After(supervisorStopBudget):
				// The supervisor leads the group of the CLI and plugin, so one kill
				// takes down all of them even if the supervisor is stopped or wedged.
				s.forceKillGroup()
				select {
				case <-s.done:
				case <-time.After(time.Second):
				}
			}
		} else {
			procgroup.Terminate(s.cmd)
			select {
			case <-s.done:
			case <-time.After(time.Second):
			}
			// The CLI can exit before its plugin. Always finish cleaning the process
			// group, including descendants that ignore SIGTERM and retain pipes.
			procgroup.Kill(s.cmd)
			select {
			case <-s.done:
			case <-time.After(time.Second):
			}
		}
		// Killing the client only closes its channel; AWS may still retain an
		// active session. Output has drained now, including startup failures.
		if id := s.output.sessionID(); id != "" && s.terminateRemote != nil {
			s.terminateRemote(id)
		}
	})
}

// sessionOutput is bounded, concurrency-safe and never forwarded to stderr/stdout.
// Readiness must come from the plugin, not an unrelated listener occupying a port.
type sessionOutput struct {
	mu             sync.Mutex
	text           string
	ready          chan struct{}
	once           sync.Once
	ownedSessionID string
	finished       bool
}

func (o *sessionOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	o.text += string(p)
	if o.ownedSessionID == "" {
		if match := sessionIDLine.FindStringSubmatch(o.text); match != nil {
			o.ownedSessionID = match[1]
		}
	}
	if len(o.text) > 16384 {
		o.text = o.text[len(o.text)-16384:]
	}
	if !o.finished && (strings.Contains(o.text, cliExitedMarker) || strings.Contains(o.text, sessionExitingLine)) {
		o.finished = true
	}
	ready := strings.Contains(o.text, "Waiting for connections...") || (strings.Contains(o.text, "Port ") && strings.Contains(o.text, " opened for sessionId "))
	o.mu.Unlock()
	if ready {
		o.once.Do(func() { close(o.ready) })
	}
	return len(p), nil
}

// ended reports that the tunnel is over or dying, as seen in its output.
func (o *sessionOutput) ended() bool        { o.mu.Lock(); defer o.mu.Unlock(); return o.finished }
func (o *sessionOutput) diagnostic() string { o.mu.Lock(); defer o.mu.Unlock(); return o.text }

func (o *sessionOutput) sessionID() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.ownedSessionID
}

type Manager struct {
	mu               sync.Mutex
	entries          map[string]*entry
	starts           map[string]*startHistory
	closed           bool
	now              func() time.Time
	lookPath         func(string) (string, error)
	command          func(string, ...string) *exec.Cmd
	terminateCommand func(context.Context, string, ...string) *exec.Cmd
	// supervisor wraps the prepared AWS CLI command in the engine-liveness watchdog.
	// Nil, or a nil result, starts the CLI directly (Windows).
	supervisor func(*exec.Cmd) (*exec.Cmd, error)
}

func NewManager() *Manager {
	return &Manager{
		entries: make(map[string]*entry), starts: make(map[string]*startHistory), now: time.Now,
		lookPath: findExecutable, command: exec.Command, terminateCommand: exec.CommandContext,
		supervisor: defaultSupervisor,
	}
}

// findExecutable also handles desktop launch environments with a minimal PATH.
func findExecutable(name string) (string, error) {
	if path, err := exec.LookPath(name); err == nil {
		return path, nil
	}
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	for _, dir := range dirs {
		if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return path, nil
		}
	}
	return "", exec.ErrNotFound
}
func tunnelKey(p domain.ConnectionProfile) string {
	return fmt.Sprintf("%q/%s", p.ID, startRoute(p))
}

func startRoute(p domain.ConnectionProfile) string {
	config := *p.SSM
	if config.DocumentName == "" {
		config.DocumentName = defaultDocumentName
	}
	if p.SSMUsesDocumentDestination() {
		p.Host, p.Port = "", 0
	}
	return fmt.Sprintf("%q/%d/%q/%q/%q/%q/%t", strings.ToLower(p.Host), p.Port, config.Profile,
		config.Region, config.InstanceID, config.DocumentName, p.SSMUsesDocumentDestination())
}

func (m *Manager) ResolveEndpoint(ctx context.Context, p domain.ConnectionProfile) (ports.ConnectionEndpoint, error) {
	if err := ctx.Err(); err != nil {
		return ports.ConnectionEndpoint{}, err
	}
	if p.ConnectionMode != "ssm" {
		return ports.ConnectionEndpoint{}, errors.New("SSM connection mode is required")
	}
	if err := p.ValidateConnectionRoute(); err != nil {
		return ports.ConnectionEndpoint{}, err
	}
	key := tunnelKey(p)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return ports.ConnectionEndpoint{}, errors.New("AWS SSM tunnel manager is closed")
	}
	e := m.entries[key]
	var stale *session
	if e != nil {
		select {
		case <-e.ready:
			if e.err != nil || !e.session.alive() {
				delete(m.entries, key)
				stale = e.session
				e = nil
			}
		default:
		}
	}
	if e == nil {
		history, err := m.allowStart(startRoute(p))
		if err != nil {
			m.mu.Unlock()
			// The dying tunnel is already out of the map; nothing else would stop it.
			if stale != nil {
				stale.stop()
			}
			return ports.ConnectionEndpoint{}, err
		}
		startCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		e = &entry{profileID: p.ID, ready: make(chan struct{}), cancel: cancel}
		m.entries[key] = e
		go func() {
			defer cancel()
			e.session, e.err = m.start(startCtx, p)
			m.mu.Lock()
			if m.entries[key] == e {
				history.recordResult(m.now(), e.err)
			}
			close(e.ready)
			m.mu.Unlock()
		}()
	}
	m.mu.Unlock()
	if stale != nil {
		stale.stop()
	}
	select {
	case <-ctx.Done():
		return ports.ConnectionEndpoint{}, ctx.Err()
	case <-e.ready:
		if e.err != nil {
			return ports.ConnectionEndpoint{}, e.err
		}
		if !e.session.alive() {
			return ports.ConnectionEndpoint{}, errors.New("AWS SSM 터널 연결이 종료되었습니다. 다시 연결하세요")
		}
		return e.session.endpoint, nil
	}
}

func (m *Manager) start(ctx context.Context, p domain.ConnectionProfile) (*session, error) {
	awsPath, err := m.lookPath("aws")
	if err != nil {
		return nil, errors.New("AWS SSM: AWS CLI를 설치하고 PATH를 확인하세요")
	}
	pluginPath, err := m.lookPath("session-manager-plugin")
	if err != nil {
		return nil, errors.New("AWS SSM: session-manager-plugin을 설치하고 PATH를 확인하세요")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("AWS SSM: 로컬 포트 할당 실패: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	args, err := startSessionArgs(p, port)
	if err != nil {
		return nil, err
	}
	cmd := m.command(awsPath, args...)
	// Preserve the credential chain and make the discovered plugin available to CLI.
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, "AWS_PAGER=", "AWS_CLI_AUTO_PROMPT=off", "PATH="+filepath.Dir(pluginPath)+string(os.PathListSeparator)+os.Getenv("PATH"))
	output := &sessionOutput{ready: make(chan struct{})}
	cmd, control, outReader, err := m.launch(cmd, output)
	if err != nil {
		return nil, err
	}
	s := &session{cmd: cmd, control: control, outReader: outReader, done: make(chan struct{}), output: output, endpoint: ports.ConnectionEndpoint{Host: "127.0.0.1", Port: port}}
	// Snapshot the route and command factory: profile edits must never retarget
	// cleanup, and request cancellation must not cancel the cleanup API call.
	config, terminateCommand := *p.SSM, m.terminateCommand
	s.terminateRemote = func(id string) { terminateRemoteSession(terminateCommand, awsPath, config, id) }
	go func() {
		s.wait()
		close(s.done)
		// Clean up unexpected exits immediately, even if no more queries arrive.
		s.stop()
	}()
	select {
	case <-ctx.Done():
		s.stop()
		return nil, errors.New("AWS SSM 연결 준비 시간이 초과되었거나 취소되었습니다. AWS 인증과 EC2 상태를 확인하세요")
	case <-s.done:
		s.stop()
		return nil, startupError(output.diagnostic())
	case <-output.ready:
	}
	if err := ctx.Err(); err != nil {
		s.stop()
		return nil, err
	}
	if !s.alive() {
		s.stop()
		return nil, startupError(output.diagnostic())
	}
	// A TCP probe would open an upstream DB connection and abandon its handshake.
	return s, nil
}

// launch starts the prepared AWS CLI command, behind the supervisor when there is
// one. It returns the process the engine owns, the supervisor's control pipe and,
// for a supervised process, the read end of its output pipe.
func (m *Manager) launch(cli *exec.Cmd, output *sessionOutput) (*exec.Cmd, *os.File, *os.File, error) {
	var cmd *exec.Cmd
	if m.supervisor != nil {
		var err error
		if cmd, err = m.supervisor(cli); err != nil {
			return nil, nil, nil, err
		}
	}
	if cmd == nil {
		cmd = cli
	}
	procgroup.Configure(cmd)
	cmd.WaitDelay = time.Second
	var control, reader, outReader, outWriter *os.File
	closeAll := func() {
		for _, f := range []*os.File{control, reader, outReader, outWriter} {
			if f != nil {
				_ = f.Close()
			}
		}
	}
	if cmd == cli {
		cmd.Stdout = output
		cmd.Stderr = output
	} else {
		var err error
		if reader, control, err = os.Pipe(); err != nil {
			return nil, nil, nil, errors.New("AWS SSM: 터널 감시 파이프를 만들지 못했습니다")
		}
		if outReader, outWriter, err = os.Pipe(); err != nil {
			closeAll()
			return nil, nil, nil, errors.New("AWS SSM: 터널 출력 파이프를 만들지 못했습니다")
		}
		cmd.ExtraFiles = []*os.File{reader}
		// The engine copies the output itself, so the reaper owns the process end to end
		// (no exec-internal copying goroutine to wait for after the supervisor is reaped).
		cmd.Stdout, cmd.Stderr = outWriter, outWriter
	}
	err := cmd.Start()
	// The supervisor holds the only read end of the control pipe and the only write
	// ends of the output pipe; the engine keeps the control write end so the kernel
	// closes it when the engine dies.
	for _, f := range []*os.File{reader, outWriter} {
		if f != nil {
			_ = f.Close()
		}
	}
	if err != nil {
		for _, f := range []*os.File{control, outReader} {
			if f != nil {
				_ = f.Close()
			}
		}
		return nil, nil, nil, errors.New("AWS SSM: AWS CLI를 실행하지 못했습니다. 설치 경로와 실행 권한을 확인하세요")
	}
	return cmd, control, outReader, nil
}

func (m *Manager) closeEntries(profileID string, all bool) {
	m.mu.Lock()
	var entries []*entry
	if all {
		m.closed = true
	}
	for key, e := range m.entries {
		if all || e.profileID == profileID {
			e.cancel()
			entries = append(entries, e)
			delete(m.entries, key)
		}
	}
	m.mu.Unlock()
	// Engine shutdown has a fixed grace period independent of profile count.
	// Wait outside the map lock and stop separate process trees concurrently.
	var wg sync.WaitGroup
	for _, e := range entries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-e.ready
			if e.session != nil {
				e.session.stop()
			}
		}()
	}
	wg.Wait()
}
func (m *Manager) CloseProfile(profileID string) { m.closeEntries(profileID, false) }
func (m *Manager) Close()                        { m.closeEntries("", true) }
