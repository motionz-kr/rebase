//go:build windows

package ssm

import (
	"os/exec"
	"testing"
)

// Windows starts the CLI directly, so there is no supervisor to substitute.
func testSupervisor(*exec.Cmd) (*exec.Cmd, error) { return nil, nil }

func killTunnelProcess(t *testing.T, s *session) { _ = s.cmd.Process.Kill() }
