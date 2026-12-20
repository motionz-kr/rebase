//go:build windows

package ssm

import "os/exec"

// Windows starts the AWS CLI directly and stops it with taskkill /T.
func defaultSupervisor(*exec.Cmd) (*exec.Cmd, error) { return nil, nil }
