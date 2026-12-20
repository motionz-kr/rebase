//go:build windows

package ssm

// wait returns once the process exited and exec has drained its output.
func (s *session) wait() { _ = s.cmd.Wait() }
