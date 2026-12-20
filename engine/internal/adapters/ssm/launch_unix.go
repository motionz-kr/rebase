//go:build !windows

package ssm

import (
	"errors"
	"os"
	"os/exec"
)

// defaultSupervisor wraps the prepared AWS CLI command in the engine's own binary
// running in supervisor mode. The CLI keeps its path, arguments and environment.
func defaultSupervisor(cli *exec.Cmd) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, errors.New("AWS SSM: 엔진 실행 파일 경로를 확인하지 못했습니다")
	}
	args := append([]string{SupervisorFlag, "--", cli.Path}, cli.Args[1:]...)
	cmd := exec.Command(exe, args...)
	cmd.Env = append(append([]string(nil), cli.Env...), SupervisorEnv+"=1")
	return cmd, nil
}
