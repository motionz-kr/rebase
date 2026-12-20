//go:build !windows

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The supervisor branch must run before flag parsing, SQLite, Keychain and the
// servers. A misused invocation has to fail at once and leave the home directory
// (where metadata.db would be created) and the CLI untouched.
func TestSupervisorModeFailsFastBeforeEngineStartup(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the engine binary")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not on PATH")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "app-engine")
	build := exec.Command(goBin, "build", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	home := filepath.Join(dir, "home")
	if err = os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "cli-ran")
	// macOS scans a freshly built binary on its first exec, which can take seconds
	// under a parallel `go test ./...`. Pay that once here so the cases below time
	// only the supervisor's own refusal.
	warmCtx, cancelWarm := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelWarm()
	warm := exec.CommandContext(warmCtx, bin, "--ssm-supervisor")
	warm.Env = []string{"HOME=" + filepath.Join(dir, "warm-home")}
	_ = warm.Run()
	if warmCtx.Err() != nil {
		t.Fatal("misused supervisor did not fail fast")
	}
	// Each case must hit the supervisor's own refusal; "token flag is required" or a
	// crash would mean the supervisor branch was never taken.
	for name, c := range map[string]struct {
		env  []string
		want string
	}{
		"no engine marker":   {[]string{"HOME=" + home}, "must be launched by the engine"},
		"not a group leader": {[]string{"HOME=" + home, "REBASE_SSM_SUPERVISOR=1"}, "must lead its own process group"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(bin, "--ssm-supervisor", "--", "/usr/bin/touch", marker)
			cmd.Env = c.env
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			done := make(chan error, 1)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			go func() { done <- cmd.Wait() }()
			select {
			case err := <-done:
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 2 {
					t.Fatalf("want supervisor refusal (exit 2), got %v", err)
				}
				if !strings.Contains(stderr.String(), "ssm supervisor: "+c.want) {
					t.Fatalf("stderr = %q, want the supervisor refusal %q", stderr.String(), c.want)
				}
			// A hang guard only: the refusal message and the untouched home prove the
			// supervisor branch ran before engine startup.
			case <-time.After(10 * time.Second):
				_ = cmd.Process.Kill()
				t.Fatal("misused supervisor did not fail fast")
			}
			if _, err := os.Stat(marker); err == nil {
				t.Fatal("CLI was started")
			}
			if entries, _ := os.ReadDir(home); len(entries) != 0 {
				t.Fatalf("engine startup touched the home directory: %v", entries)
			}
		})
	}
}
