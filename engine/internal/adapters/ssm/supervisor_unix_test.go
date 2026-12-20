//go:build !windows

package ssm

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Re-runs the test binary as the supervisor so the production RunSupervisor is
// what executes. Arguments after the first "--" are exactly what the engine passes.
func TestSSMSupervisorHelper(t *testing.T) {
	if os.Getenv("REBASE_SSM_SUPERVISOR_HELPER") != "1" {
		return
	}
	if dir := os.Getenv("REBASE_SSM_SUPERVISOR_GATE_DIR"); dir != "" {
		// Hold the real supervisor at the points where an engine death races CLI start.
		gate := func(reached, release string) func() {
			return func() {
				_ = os.WriteFile(filepath.Join(dir, reached), nil, 0600)
				for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
					if _, err := os.Stat(filepath.Join(dir, release)); err == nil {
						return
					}
				}
			}
		}
		supervisorHooks.beforeStart = gate("before-start", "go-before")
		supervisorHooks.afterStart = gate("after-start", "go-after")
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(RunSupervisor(append([]string{os.Args[0]}, os.Args[i+1:]...)))
		}
	}
	os.Exit(1)
}

// testSupervisor is the Manager.supervisor used by tests: the same wrapping as
// production, but pointing at the test binary instead of the engine binary.
func testSupervisor(cli *exec.Cmd) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := append([]string{"-test.run=^TestSSMSupervisorHelper$", "--", SupervisorFlag, "--", cli.Path}, cli.Args[1:]...)
	cmd := exec.Command(exe, args...)
	cmd.Env = append(append([]string(nil), cli.Env...), SupervisorEnv+"=1", "REBASE_SSM_SUPERVISOR_HELPER=1")
	return cmd, nil
}

// killTunnelProcess fails the AWS CLI stand-in itself, not the supervisor.
func killTunnelProcess(t *testing.T, s *session) {
	t.Helper()
	out, err := exec.Command("pgrep", "-P", strconv.Itoa(s.cmd.Process.Pid)).Output()
	if err != nil {
		t.Fatalf("no CLI child under supervisor %d: %v", s.cmd.Process.Pid, err)
	}
	pid, err := strconv.Atoi(strings.Fields(string(out))[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
}

// supervised is a supervisor started directly by a test. Its control pipe's write
// end is the engine's end; closing it is how an engine "dies".
type supervised struct {
	cmd    *exec.Cmd
	w      *os.File
	done   chan struct{}
	stdout *bytes.Buffer
	stderr *bytes.Buffer
}

// superviseCmd builds the supervisor invocation the engine would make, in its own
// process group, with the control pipe's read end as fd 3.
func superviseCmd(t *testing.T, env []string, cli string, cliArgs ...string) (*exec.Cmd, *os.File) {
	t.Helper()
	cmd, err := testSupervisor(&exec.Cmd{Path: cli, Args: append([]string{cli}, cliArgs...), Env: env})
	if err != nil {
		t.Fatal(err)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.ExtraFiles = []*os.File{r}
	t.Cleanup(func() { _ = r.Close() })
	return cmd, w
}

func supervise(t *testing.T, env []string, closeControl bool, cli string, cliArgs ...string) *supervised {
	t.Helper()
	cmd, w := superviseCmd(t, env, cli, cliArgs...)
	s := &supervised{cmd: cmd, w: w, done: make(chan struct{}), stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	cmd.Stdout, cmd.Stderr = s.stdout, s.stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait(); close(s.done) }()
	// Single teardown path: close the control pipe, give the supervisor a bounded
	// time to clean its group, and only then force-kill the group it leads.
	t.Cleanup(func() {
		_ = s.w.Close()
		select {
		case <-s.done:
		case <-time.After(4 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-s.done
		}
	})
	if closeControl {
		s.closeControl()
	}
	return s
}

func (s *supervised) closeControl() { _ = s.w.Close() }

func (s *supervised) waitExit(t *testing.T, within time.Duration) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(within):
		t.Fatalf("supervisor did not exit within %s", within)
	}
}

func processGone(pid int) bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

func TestSupervisorRejectsInvalidInvocations(t *testing.T) {
	exe, _ := os.Executable()
	marker := filepath.Join(t.TempDir(), "cli-ran")
	base := append(os.Environ(), "REBASE_SSM_SUPERVISOR_HELPER=1")
	withMarker := append(append([]string(nil), base...), SupervisorEnv+"=1")
	touch := []string{SupervisorFlag, "--", "/usr/bin/touch", marker}
	cases := []struct {
		name   string
		env    []string
		args   []string
		pipe   bool
		leader bool
	}{
		{"missing engine marker", base, touch, true, true},
		{"no control fd", withMarker, touch, false, true},
		{"no cli", withMarker, []string{SupervisorFlag, "--"}, true, true},
		{"no separator", withMarker, []string{SupervisorFlag, "/usr/bin/touch", marker}, true, true},
		{"not a group leader", withMarker, touch, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := exec.Command(exe, append([]string{"-test.run=^TestSSMSupervisorHelper$", "--"}, c.args...)...)
			cmd.Env = c.env
			if c.leader {
				cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			}
			if c.pipe {
				r, w, _ := os.Pipe()
				defer w.Close()
				cmd.ExtraFiles = []*os.File{r}
				defer r.Close()
			}
			assertSupervisorRefuses(t, cmd, marker)
		})
	}
}

func TestSupervisorRejectsNonPipeAndWriteOnlyControlFD(t *testing.T) {
	exe, _ := os.Executable()
	marker := filepath.Join(t.TempDir(), "cli-ran")
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer devnull.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	for name, fd := range map[string]*os.File{"not a pipe": devnull, "write end": w} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(exe, "-test.run=^TestSSMSupervisorHelper$", "--", SupervisorFlag, "--", "/usr/bin/touch", marker)
			cmd.Env = append(os.Environ(), "REBASE_SSM_SUPERVISOR_HELPER=1", SupervisorEnv+"=1")
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			cmd.ExtraFiles = []*os.File{fd}
			assertSupervisorRefuses(t, cmd, marker)
		})
	}
}

// A refusal must be the supervisor's own diagnostic (not an unrelated crash), fast,
// and must not have started the CLI.
func assertSupervisorRefuses(t *testing.T, cmd *exec.Cmd, marker string) {
	t.Helper()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 {
			t.Fatalf("want exit code 2, got %v; stderr=%s", err, stderr.String())
		}
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("invalid invocation did not fail fast")
	}
	if !strings.Contains(stderr.String(), "ssm supervisor:") {
		t.Fatalf("missing supervisor diagnostic: %q", stderr.String())
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("CLI was started by an invalid supervisor invocation")
	}
}

func TestSupervisorDoesNotStartCLIWhenEngineAlreadyGone(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "cli-ran")
	s := supervise(t, os.Environ(), true, "/usr/bin/touch", marker)
	s.waitExit(t, 2*time.Second)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("CLI ran although the control pipe was already closed")
	}
}

func TestSupervisorKeepsControlPipeAwayFromCLI(t *testing.T) {
	// The CLI records whether it inherited fd 3, which would hide the engine's death.
	out := filepath.Join(t.TempDir(), "inherited")
	s := supervise(t, os.Environ(), false, "/bin/sh", "-c", `if [ -e /dev/fd/3 ]; then echo yes; else echo no; fi > "$0"`, out)
	deadline := time.Now().Add(3 * time.Second)
	for {
		if data, err := os.ReadFile(out); err == nil && len(data) > 0 {
			if strings.TrimSpace(string(data)) != "no" {
				t.Fatalf("CLI inherited the control pipe: %q", data)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("CLI stand-in never reported")
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.closeControl()
	s.waitExit(t, 3*time.Second)
}

func TestSupervisorEOFStopsCLIAndPluginInOneGroup(t *testing.T) {
	files := newDescFiles(t.TempDir())
	exe, _ := os.Executable()
	s := supervise(t, append(os.Environ(), files.env("parent")...), false, exe, "-test.run=^TestSSMDescendantHelper$", "--", "0")
	t.Cleanup(func() { killRecorded(files.cli); killRecorded(files.plugin) })
	cli, plugin := waitPID(t, files.cli), waitPID(t, files.plugin)
	for name, pid := range map[string]int{"cli": cli, "plugin": plugin} {
		if pgid := processGroup(pid); pgid != s.cmd.Process.Pid {
			t.Fatalf("%s is in group %d, want the supervisor's %d", name, pgid, s.cmd.Process.Pid)
		}
	}
	started := time.Now()
	s.closeControl()
	s.waitExit(t, 4*time.Second)
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Errorf("teardown took %s", elapsed)
	}
	waitGone(t, cli)
	waitGone(t, plugin)
}

func waitPID(t *testing.T, file string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if data, err := os.ReadFile(file); err == nil {
			if pid, err := strconv.Atoi(string(data)); err == nil {
				return pid
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("plugin stand-in never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !processGone(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("process %d survived supervisor teardown", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
