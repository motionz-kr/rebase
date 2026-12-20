//go:build !windows

package ssm

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The CLI ends by itself while the engine is alive: the supervisor announces it on
// the engine's output pipe, removes the plugin, and the whole group goes with it.
func TestSupervisorCLIExitAnnouncesAndCleansPlugin(t *testing.T) {
	files := newDescFiles(t.TempDir())
	exe, _ := os.Executable()
	s := supervise(t, append(os.Environ(), files.env("parent")...), false, exe, "-test.run=^TestSSMDescendantHelper$", "--", "0")
	t.Cleanup(func() { killRecorded(files.cli); killRecorded(files.plugin) })
	cli, plugin := waitPID(t, files.cli), waitPID(t, files.plugin)
	// Only the CLI parent dies, leaving a SIGTERM-ignoring plugin behind.
	if err := os.WriteFile(files.exit, []byte("exit"), 0600); err != nil {
		t.Fatal(err)
	}
	s.waitExit(t, 4*time.Second)
	if !strings.Contains(s.stdout.String(), cliExitedMarker) {
		t.Fatalf("supervisor did not announce the CLI exit on stdout: %q", s.stdout.String())
	}
	waitGone(t, cli)
	waitGone(t, plugin)
}

// The engine is gone, so the supervisor's stdout has no reader. Announcing the CLI's
// exit must not kill the supervisor (SIGPIPE) before it tears the group down.
func TestSupervisorCLIExitWithClosedOutputStillCleansPlugin(t *testing.T) {
	files := newDescFiles(t.TempDir())
	exe, _ := os.Executable()
	t.Cleanup(func() { killRecorded(files.cli); killRecorded(files.plugin) })
	// NO_READY: the plugin must not itself die writing to the broken pipe.
	env := append(append(os.Environ(), files.env("parent")...), "REBASE_SSM_DESCENDANT_NO_READY=1")
	cmd, w := superviseCmd(t, env, exe, "-test.run=^TestSSMDescendantHelper$", "--", "0")
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = outW, outW
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = outW.Close()
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = w.Close()
		select {
		case <-done:
		case <-time.After(4 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-done
		}
		_ = outR.Close()
	})
	waitPID(t, files.cli)
	waitPID(t, files.plugin)
	_ = outR.Close() // nobody reads the supervisor's output any more
	if err = os.WriteFile(files.exit, []byte("exit"), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("supervisor did not finish")
	}
	// A supervisor killed by SIGPIPE dies without tearing the plugin down.
	if data, err := os.ReadFile(files.plugin); err == nil {
		pid, _ := strconv.Atoi(string(data))
		waitGone(t, pid)
	}
}

// EOF racing the CLI start, on both sides of cmd.Start, must still end with the
// freshly started group gone.
func TestSupervisorEOFRacingCLIStartLeavesNothingBehind(t *testing.T) {
	for _, tc := range []struct{ name, holdAt string }{{"before cmd.Start", "before-start"}, {"after cmd.Start", "after-start"}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			files := newDescFiles(dir)
			gates := filepath.Join(dir, "gates")
			if err := os.Mkdir(gates, 0700); err != nil {
				t.Fatal(err)
			}
			exe, _ := os.Executable()
			env := append(append(os.Environ(), files.env("parent")...), "REBASE_SSM_SUPERVISOR_GATE_DIR="+gates)
			s := supervise(t, env, false, exe, "-test.run=^TestSSMDescendantHelper$", "--", "0")
			t.Cleanup(func() { killRecorded(files.cli); killRecorded(files.plugin) })
			release := func(name string) { _ = os.WriteFile(filepath.Join(gates, name), nil, 0600) }
			waitFile := func(name string) {
				for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
					if _, err := os.Stat(filepath.Join(gates, name)); err == nil {
						return
					}
					if time.Now().After(deadline) {
						t.Fatalf("supervisor never reached %s", name)
					}
				}
			}
			if tc.holdAt == "before-start" {
				waitFile("before-start")
				s.closeControl()
				time.Sleep(50 * time.Millisecond) // let the supervisor observe EOF
				release("go-before")
				release("go-after")
			} else {
				release("go-before")
				waitFile("after-start")
				s.closeControl()
				time.Sleep(50 * time.Millisecond)
				release("go-after")
			}
			s.waitExit(t, 4*time.Second)
			// Whatever the CLI managed to start before it was stopped must be gone too.
			time.Sleep(300 * time.Millisecond)
			for _, file := range []string{files.cli, files.plugin} {
				if data, err := os.ReadFile(file); err == nil {
					if pid, err := strconv.Atoi(string(data)); err == nil {
						waitGone(t, pid)
					}
				}
			}
		})
	}
}
