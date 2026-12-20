//go:build !windows

package ssm

import (
	"context"
	"fmt"
	"github.com/smlee/database-local-engine/engine/internal/adapters/procgroup"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Models an AWS CLI parent that exits while a plugin keeps its inherited pipes
// and listener open, or a CLI that does not respond to SIGTERM.
func TestSSMDescendantHelper(t *testing.T) {
	mode := os.Getenv("REBASE_SSM_DESCENDANT_MODE")
	if mode == "" {
		return
	}
	if mode == "parent" {
		if file := os.Getenv("REBASE_SSM_CLI_PID"); file != "" {
			_ = os.WriteFile(file, []byte(strconv.Itoa(os.Getpid())), 0600)
		}
		exe, _ := os.Executable()
		cmd := exec.Command(exe, "-test.run=^TestSSMDescendantHelper$", "--", os.Args[len(os.Args)-1])
		cmd.Env = append(os.Environ(), "REBASE_SSM_DESCENDANT_MODE=child")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if cmd.Start() != nil {
			os.Exit(1)
		}
		_ = os.WriteFile(os.Getenv("REBASE_SSM_CHILD_PID"), []byte(strconv.Itoa(cmd.Process.Pid)), 0600)
		for {
			if _, err := os.Stat(os.Getenv("REBASE_SSM_PARENT_EXIT")); err == nil {
				code, _ := strconv.Atoi(os.Getenv("REBASE_SSM_PARENT_EXIT_CODE"))
				os.Exit(code)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	signal.Ignore(syscall.SIGTERM)
	ln, err := net.Listen("tcp", "127.0.0.1:"+os.Args[len(os.Args)-1])
	if err != nil {
		os.Exit(1)
	}
	if os.Getenv("REBASE_SSM_DESCENDANT_NO_READY") != "1" {
		fmt.Println("Waiting for connections...")
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			os.Exit(0)
		}
		_ = c.Close()
	}
}

// descFiles are the rendezvous files of the CLI -> plugin stand-in pair.
type descFiles struct{ exit, plugin, cli string }

func newDescFiles(dir string) descFiles {
	return descFiles{exit: filepath.Join(dir, "exit"), plugin: filepath.Join(dir, "plugin-pid"), cli: filepath.Join(dir, "cli-pid")}
}

func (f descFiles) env(mode string) []string {
	return []string{"REBASE_SSM_DESCENDANT_MODE=" + mode, "REBASE_SSM_PARENT_EXIT=" + f.exit, "REBASE_SSM_CHILD_PID=" + f.plugin, "REBASE_SSM_CLI_PID=" + f.cli}
}

func descendantManager(t *testing.T, mode string) (*Manager, string) {
	m, files := descendantManagerFiles(t, mode)
	return m, files.exit
}

func descendantManagerFiles(t *testing.T, mode string) (*Manager, descFiles) {
	t.Helper()
	m := helperManager(t)
	files := newDescFiles(t.TempDir())
	factory := m.command
	m.command = func(name string, args ...string) *exec.Cmd {
		cmd := factory(name, args...)
		cmd.Args[1] = "-test.run=^TestSSMDescendantHelper$"
		cmd.Env = append(cmd.Env, files.env(mode)...)
		return cmd
	}
	// Runs even when an assertion fails, so the intentionally stubborn processes
	// never leak. Only processes recorded by this test, and only if still ours.
	t.Cleanup(func() {
		m.Close()
		killRecorded(files.plugin)
		killRecorded(files.cli)
	})
	return m, files
}

// killRecorded force-stops a recorded stand-in, but only if the PID still names a
// process of this test binary (never a recycled PID).
func killRecorded(file string) {
	if data, err := os.ReadFile(file); err == nil {
		if pid, err := strconv.Atoi(string(data)); err == nil {
			killOwned(pid)
		}
	}
}

func assertPortClosed(t *testing.T, port int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 50*time.Millisecond)
		if err != nil {
			return
		}
		_ = conn.Close()
		if time.Now().After(deadline) {
			t.Fatalf("SSM process still listens on %d after cleanup", port)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCloseProfileKillsPluginAfterCLIExits(t *testing.T) {
	m, exitFile := descendantManager(t, "parent")
	ep, err := m.ResolveEndpoint(context.Background(), ssmProfile())
	if err != nil {
		t.Fatal(err)
	}
	e := m.entries[tunnelKey(ssmProfile())]
	if err = os.WriteFile(exitFile, []byte("exit"), 0600); err != nil {
		t.Fatal(err)
	}
	// The supervisor reports the session as ended only after it has also cleaned
	// up the plugin, which ignores SIGTERM and so costs one full grace period.
	select {
	case <-e.session.done:
	case <-time.After(6 * time.Second):
		t.Fatal("CLI parent did not exit")
	}
	m.CloseProfile(ssmProfile().ID)
	assertPortClosed(t, ep.Port)
}

func TestCloseStopsMultipleStubbornSessionsConcurrently(t *testing.T) {
	m, _ := descendantManager(t, "stubborn")
	var ports []int
	for i := 0; i < 4; i++ {
		p := ssmProfile()
		p.ID = fmt.Sprintf("p%d", i)
		ep, err := m.ResolveEndpoint(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		ports = append(ports, ep.Port)
	}
	started := time.Now()
	m.Close()
	if elapsed := time.Since(started); elapsed > 2500*time.Millisecond {
		t.Errorf("shutdown took %s; must fit the desktop engine's 3-second grace period", elapsed)
	}
	for _, port := range ports {
		assertPortClosed(t, port)
	}
}

// A stopped supervisor cannot see the control pipe close. The 2-second fallback must
// then take down the whole group, including the CLI and its plugin.
func TestCloseProfileForceKillsWholeGroupWhenSupervisorIsStopped(t *testing.T) {
	m, files := descendantManagerFiles(t, "parent")
	ep, err := m.ResolveEndpoint(context.Background(), ssmProfile())
	if err != nil {
		t.Fatal(err)
	}
	s := m.entries[tunnelKey(ssmProfile())].session
	cli, plugin := waitPID(t, files.cli), waitPID(t, files.plugin)
	var forced atomic.Int32
	s.killGroup = func(cmd *exec.Cmd) { forced.Add(1); procgroup.Kill(cmd) }
	if err = syscall.Kill(s.cmd.Process.Pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	m.CloseProfile(ssmProfile().ID)
	if elapsed := time.Since(started); elapsed < 1500*time.Millisecond || elapsed > 5*time.Second {
		t.Errorf("fallback took %s, want about the 2-second supervisor budget", elapsed)
	}
	if s.alive() {
		t.Fatal("stopped supervisor survived the fallback")
	}
	if forced.Load() != 1 {
		t.Fatalf("fallback signalled the group %d times, want 1", forced.Load())
	}
	waitGone(t, cli)
	waitGone(t, plugin)
	assertPortClosed(t, ep.Port)
}

// The supervisor ends by itself right at the fallback boundary. Reaping and
// signalling are mutually exclusive, so no signal may follow the reap.
func TestFallbackDoesNotSignalAfterSupervisorWasReaped(t *testing.T) {
	m, files := descendantManagerFiles(t, "parent")
	if _, err := m.ResolveEndpoint(context.Background(), ssmProfile()); err != nil {
		t.Fatal(err)
	}
	s := m.entries[tunnelKey(ssmProfile())].session
	cli, plugin := waitPID(t, files.cli), waitPID(t, files.plugin)
	var forced atomic.Int32
	s.killGroup = func(cmd *exec.Cmd) { forced.Add(1); procgroup.Kill(cmd) }
	pid := s.cmd.Process.Pid
	s.beforeFallback = func() {
		// Reached once the 2-second budget ran out with the supervisor stopped: let it
		// finish on its own and wait until the engine has reaped it.
		_ = syscall.Kill(pid, syscall.SIGCONT)
		for deadline := time.Now().Add(5 * time.Second); !s.isReaped() && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		}
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	m.CloseProfile(ssmProfile().ID)
	if !s.isReaped() {
		t.Fatal("supervisor was never reaped")
	}
	if n := forced.Load(); n != 0 {
		t.Fatalf("group was signalled %d times after the supervisor was reaped", n)
	}
	waitGone(t, cli)
	waitGone(t, plugin)
}

func TestResolveEndpointReplacesTunnelAfterCLIExit(t *testing.T) {
	m, files := descendantManagerFiles(t, "parent")
	first, err := m.ResolveEndpoint(context.Background(), ssmProfile())
	if err != nil {
		t.Fatal(err)
	}
	old := m.entries[tunnelKey(ssmProfile())].session
	if err = os.WriteFile(files.exit, []byte("exit"), 0600); err != nil {
		t.Fatal(err)
	}
	// The supervisor is still tearing the plugin down here: the endpoint is dying
	// and must not be handed out again.
	deadline := time.Now().Add(3 * time.Second)
	for old.alive() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if old.alive() {
		t.Fatal("session still considered usable after its CLI exited")
	}
	_ = os.Remove(files.exit)
	second, err := m.ResolveEndpoint(context.Background(), ssmProfile())
	if err != nil {
		t.Fatal(err)
	}
	if second.Port == first.Port {
		t.Fatalf("dying tunnel on %d was reused", first.Port)
	}
	assertPortClosed(t, first.Port)
}

// AWS ends a session (TerminateSession, idle timeout) and the plugin says so; the
// plugin may linger, but the tunnel must not be reused.
func TestResolveEndpointReplacesTunnelAfterSessionExitingOutput(t *testing.T) {
	m := helperManager(t)
	gate := filepath.Join(t.TempDir(), "exiting")
	factory := m.command
	m.command = func(name string, args ...string) *exec.Cmd {
		cmd := factory(name, args...)
		cmd.Env = append(cmd.Env, "REBASE_SSM_HELPER_EXITING_GATE="+gate)
		return cmd
	}
	first, err := m.ResolveEndpoint(context.Background(), ssmProfile())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for m.entries[tunnelKey(ssmProfile())].session.alive() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if err = os.Remove(gate); err != nil {
		t.Fatal(err)
	}
	second, err := m.ResolveEndpoint(context.Background(), ssmProfile())
	if err != nil {
		t.Fatal(err)
	}
	if second.Port == first.Port {
		t.Fatal("tunnel whose session already exited was reused")
	}
	assertPortClosed(t, first.Port)
}

// A tunnel the plugin has already ended must still be cleaned up when the restart
// limit refuses its replacement: the entry is gone from the map, so nothing else
// would ever stop it.
func TestEndedTunnelIsStoppedEvenWhenRestartIsRefused(t *testing.T) {
	m := helperManager(t)
	gate := filepath.Join(t.TempDir(), "exiting")
	factory := m.command
	m.command = func(name string, args ...string) *exec.Cmd {
		cmd := factory(name, args...)
		cmd.Env = append(cmd.Env, "REBASE_SSM_HELPER_EXITING_GATE="+gate)
		return cmd
	}
	victim, err := m.ResolveEndpoint(context.Background(), ssmProfile())
	if err != nil {
		t.Fatal(err)
	}
	// Use up the route's start allowance (five per minute) with short-lived profiles.
	for i := 0; i < 4; i++ {
		p := ssmProfile()
		p.ID = fmt.Sprintf("filler-%d", i)
		if _, err = m.ResolveEndpoint(context.Background(), p); err != nil {
			t.Fatal(err)
		}
		m.CloseProfile(p.ID)
	}
	if err = os.WriteFile(gate, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); m.entries[tunnelKey(ssmProfile())].session.alive() && time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
	}
	if _, err = m.ResolveEndpoint(context.Background(), ssmProfile()); err == nil {
		t.Fatal("expected the restart limit to refuse a new tunnel")
	}
	assertPortClosed(t, victim.Port)
}
