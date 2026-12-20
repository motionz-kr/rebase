//go:build !windows

package ssm

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Plays the engine process: opens a tunnel through the production Manager (the
// AWS CLI stand-in starts a separate SIGTERM-ignoring plugin stand-in that owns
// the listener) and then idles until the parent test kills it without any chance
// to clean up.
func TestSSMEngineRoleHelper(t *testing.T) {
	mode := os.Getenv("REBASE_SSM_ENGINE_ROLE")
	if mode == "" {
		return
	}
	m := helperManager(t)
	factory := m.command
	m.command = func(name string, args ...string) *exec.Cmd {
		cmd := factory(name, args...)
		cmd.Args[1] = "-test.run=^TestSSMDescendantHelper$"
		cmd.Env = append(cmd.Env, "REBASE_SSM_DESCENDANT_MODE=parent")
		fmt.Printf("PORT %s\n", cmd.Args[len(cmd.Args)-1])
		return cmd
	}
	ep, err := m.ResolveEndpoint(context.Background(), ssmProfile())
	if mode == "starting" {
		// Readiness never arrives, so this blocks until the parent kills us.
		os.Exit(0)
	}
	if err != nil {
		fmt.Println("ERROR", err)
		os.Exit(1)
	}
	fmt.Printf("READY %d\n", ep.Port)
	time.Sleep(time.Minute)
	os.Exit(0)
}

func portOpen(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 100*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func waitPortOpen(t *testing.T, port int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !portOpen(port) {
		if time.Now().After(deadline) {
			t.Fatalf("tunnel stand-in never listened on %d", port)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// ownedPIDs is the one place that remembers every process a test started, so
// teardown signals only those, and only while they are still this binary's.
type ownedPIDs struct {
	mu         sync.Mutex
	pids       []int
	supervisor int
}

func (o *ownedPIDs) setSupervisor(pid int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.supervisor = pid
}

func (o *ownedPIDs) supervisorPID() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.supervisor
}

func (o *ownedPIDs) add(pid int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, known := range o.pids {
		if known == pid {
			return
		}
	}
	o.pids = append(o.pids, pid)
}

func (o *ownedPIDs) killAll() {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, pid := range o.pids {
		killOwned(pid)
	}
}

// runsTestBinary reports whether pid is still a process of this test binary.
func runsTestBinary(pid int) bool {
	if pid <= 1 {
		return false
	}
	out, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	exe, _ := os.Executable()
	return err == nil && strings.Contains(string(out), exe)
}

// killOwned force-stops pid only if it still runs this test binary.
func killOwned(pid int) {
	if runsTestBinary(pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// awaitSupervisorTeardown gives the supervisor its own group teardown first: it
// also reaches a plugin started after the tracker's last pass. If the supervisor
// is still alive it still leads its group, so that group id cannot have been reused.
func awaitSupervisorTeardown(pid int) {
	if pid <= 1 {
		return
	}
	for deadline := time.Now().Add(3 * time.Second); !processGone(pid) && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if !processGone(pid) && runsTestBinary(pid) {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
}

func childOf(parent int) int {
	out, err := exec.Command("pgrep", "-P", strconv.Itoa(parent)).Output()
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.Fields(string(out) + " 0")[0])
	return pid
}

func processGroup(pid int) int {
	out, err := exec.Command("ps", "-o", "pgid=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return 0
	}
	pgid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return pgid
}

func killEngineRole(t *testing.T, mode, wantLine string) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	files := newDescFiles(t.TempDir())
	engine := exec.Command(exe, "-test.run=^TestSSMEngineRoleHelper$")
	engine.Env = append(append(os.Environ(), "REBASE_SSM_ENGINE_ROLE="+mode), files.env("")[1:]...)
	if mode == "starting" {
		// The plugin listens but never prints readiness: startup stays pending.
		engine.Env = append(engine.Env, "REBASE_SSM_DESCENDANT_NO_READY=1")
	}
	out, err := engine.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = engine.Start(); err != nil {
		t.Fatal(err)
	}
	owned := &ownedPIDs{}
	engineGone := make(chan struct{})
	go func() { _ = engine.Wait(); close(engineGone) }()
	// Track every tunnel process from the moment it can exist, before any later check
	// can fail the test, so teardown always knows what to stop.
	collect := func() {
		if pid := childOf(engine.Process.Pid); pid != 0 {
			owned.add(pid)
			owned.setSupervisor(pid)
		}
		for _, file := range []string{files.cli, files.plugin} {
			if data, err := os.ReadFile(file); err == nil {
				if pid, err := strconv.Atoi(string(data)); err == nil {
					owned.add(pid)
				}
			}
		}
	}
	stopTracking, trackerDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(trackerDone)
		for {
			select {
			case <-stopTracking:
				collect() // one last pass, so nothing started since the previous poll is missed
				return
			case <-time.After(5 * time.Millisecond):
				collect()
			}
		}
	}()
	// One teardown, in order: stop the tracker and wait for its final pass (the engine
	// must still be alive, or its supervisor child is no longer discoverable), then
	// kill the engine stand-in if it is still ours, let the supervisor finish its own
	// group teardown, and only then stop recorded processes that are still ours.
	t.Cleanup(func() {
		close(stopTracking)
		<-trackerDone
		select {
		case <-engineGone:
		default:
			_ = syscall.Kill(engine.Process.Pid, syscall.SIGKILL)
			<-engineGone
		}
		awaitSupervisorTeardown(owned.supervisorPID())
		owned.killAll()
	})
	seen := make(chan map[string]string, 1)
	go func() {
		got := map[string]string{}
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			if fields := strings.Fields(lines.Text()); len(fields) == 2 {
				got[fields[0]] = fields[1]
				if fields[0] == wantLine {
					break
				}
			}
		}
		seen <- got
	}()
	var lines map[string]string
	select {
	case lines = <-seen:
	case <-time.After(10 * time.Second):
		t.Fatal("engine role never reported " + wantLine)
	}
	port, _ := strconv.Atoi(lines["PORT"])
	waitPortOpen(t, port)
	plugin, cli := waitPID(t, files.plugin), waitPID(t, files.cli)
	var supervisor int
	for deadline := time.Now().Add(5 * time.Second); supervisor == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		supervisor = childOf(engine.Process.Pid)
	}
	if supervisor == 0 {
		t.Fatal("engine has no supervisor child")
	}
	if supervisor == cli || cli == plugin {
		t.Fatalf("expected distinct supervisor/CLI/plugin processes, got %d/%d/%d", supervisor, cli, plugin)
	}
	// One group, led by the supervisor, so one signal can reach all three.
	for name, pid := range map[string]int{"supervisor": supervisor, "cli": cli, "plugin": plugin} {
		if pgid := processGroup(pid); pgid != supervisor {
			t.Fatalf("%s %d is in group %d, want the supervisor's group %d", name, pid, pgid, supervisor)
		}
	}
	if err = syscall.Kill(engine.Process.Pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	<-engineGone
	for name, pid := range map[string]int{"supervisor": supervisor, "cli": cli, "plugin": plugin} {
		deadline := time.Now().Add(5 * time.Second)
		for !processGone(pid) {
			if time.Now().After(deadline) {
				t.Fatalf("%s %d survived its engine's SIGKILL", name, pid)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if portOpen(port) {
		t.Fatalf("tunnel still listens on %d after its engine was SIGKILLed", port)
	}
}

func TestEngineSIGKILLDuringStartupLeavesNoTunnelProcess(t *testing.T) {
	killEngineRole(t, "starting", "PORT")
}

func TestEngineSIGKILLAfterReadyLeavesNoTunnelProcess(t *testing.T) {
	killEngineRole(t, "ready", "READY")
}
