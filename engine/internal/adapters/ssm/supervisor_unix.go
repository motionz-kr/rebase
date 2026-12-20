//go:build !windows

package ssm

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

// supervisorHooks lets tests hold the supervisor at the two points where an engine
// death races with the CLI start. They are nil in production.
var supervisorHooks struct{ beforeStart, afterStart func() }

// RunSupervisor runs the watchdog and returns the process exit code. args is the
// full os.Args: [exe, SupervisorFlag, "--", cliPath, cliArgs...]. The control
// pipe's read end must be inherited as fd 3, SupervisorEnv must be set and the
// process must lead its own group. Anything else is a misuse and fails immediately
// (exit code 2) without starting the CLI.
//
// Once the CLI has been started this function never returns normally: teardown ends
// by SIGKILLing the whole group, the supervisor included.
func RunSupervisor(args []string) int {
	fail := func(msg string) int {
		fmt.Fprintln(os.Stderr, "ssm supervisor: "+msg)
		return 2
	}
	if os.Getenv(SupervisorEnv) != "1" {
		return fail("must be launched by the engine")
	}
	if len(args) < 4 || args[1] != SupervisorFlag || args[2] != "--" || args[3] == "" {
		return fail("invalid arguments")
	}
	// The teardown signals the group; it must be our own, never the engine's.
	if syscall.Getpgrp() != os.Getpid() {
		return fail("must lead its own process group")
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(supervisorControlFD, &st); err != nil || st.Mode&syscall.S_IFMT != syscall.S_IFIFO {
		return fail("control pipe is missing")
	}
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, supervisorControlFD, syscall.F_GETFL, 0)
	if errno != 0 || flags&syscall.O_ACCMODE != syscall.O_RDONLY {
		return fail("control pipe must be the read end")
	}
	// The CLI and plugin must never hold the control pipe, or the engine's death
	// would not be observable.
	syscall.CloseOnExec(supervisorControlFD)
	if err := syscall.SetNonblock(supervisorControlFD, true); err != nil {
		return fail("control pipe cannot be made non-blocking")
	}
	control := os.NewFile(uintptr(supervisorControlFD), "ssm-control")
	if control == nil {
		return fail("control pipe is unusable")
	}

	// An engine that is already gone must not get a CLI at all.
	if err := control.SetReadDeadline(time.Now().Add(5 * time.Millisecond)); err != nil {
		return fail("control pipe cannot be polled")
	}
	var buf [64]byte
	if _, err := control.Read(buf[:]); err != nil {
		switch {
		case errors.Is(err, io.EOF):
			return 0
		case !errors.Is(err, os.ErrDeadlineExceeded):
			return fail("control pipe read failed")
		}
	}
	if err := control.SetReadDeadline(time.Time{}); err != nil {
		return fail("control pipe cannot be polled")
	}
	controlEnded := make(chan error, 1)
	go func() {
		// The engine never writes; any read result other than data means it is gone.
		for {
			if _, err := control.Read(buf[:]); err != nil {
				controlEnded <- err
				return
			}
		}
	}()
	// Notify (not Ignore): an ignored disposition would be inherited by the CLI and
	// plugin and defeat the graceful SIGTERM; a handled signal resets on exec. The
	// group SIGTERM sent below also lands here and is simply dropped.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	// A dead engine leaves our stdout without a reader. Absorb SIGPIPE (Notify, never
	// Ignore, which the CLI would inherit) so a write only fails with EPIPE instead of
	// killing us before the teardown below.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)

	if hook := supervisorHooks.beforeStart; hook != nil {
		hook()
	}
	cmd := exec.Command(args[3], args[4:]...)
	cmd.Env = withoutSupervisorEnv(os.Environ())
	// The engine's output pipe is inherited directly: readiness and SessionId lines
	// reach the engine unchanged and nothing is buffered here. The CLI stays in the
	// supervisor's group on purpose.
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "ssm supervisor: could not start the AWS CLI")
		return 127
	}
	if hook := supervisorHooks.afterStart; hook != nil {
		hook()
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()

	select {
	case err := <-controlEnded:
		if !errors.Is(err, io.EOF) {
			fmt.Fprintln(os.Stderr, "ssm supervisor: control pipe failed; cleaning up")
		}
	case <-signals:
	case <-exited:
		// Best effort and off the teardown path: a write that blocks or fails must
		// never delay or skip the cleanup.
		written := make(chan struct{})
		go func() { _, _ = os.Stdout.WriteString(cliExitedMarker); close(written) }()
		select {
		case <-written:
		case <-time.After(100 * time.Millisecond):
		}
	}
	return teardown(exited)
}

// teardown ends the whole group, supervisor last. Reaping the CLI first is safe:
// the group stays allocated while its leader, this process, is alive.
func teardown(cliExited <-chan struct{}) int {
	pgid := syscall.Getpgrp()
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	select {
	case <-cliExited:
		time.Sleep(supervisorPluginGrace)
	case <-time.After(supervisorGrace):
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	// Only reachable if the kill itself failed.
	return 1
}

func withoutSupervisorEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, SupervisorEnv+"=") {
			out = append(out, kv)
		}
	}
	return out
}
