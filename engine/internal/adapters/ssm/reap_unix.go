//go:build !windows

package ssm

import (
	"errors"
	"io"
	"syscall"
	"time"
)

const reapPollInterval = 50 * time.Millisecond

// wait returns once the process is reaped and its output has been handled.
//
// A supervised process is not waited for with cmd.Wait: it is polled with
// wait4(WNOHANG) while holding s.mu, and reaped is recorded under the same lock.
// The stop() fallback signals the supervisor's group under that lock only while
// !reaped, so a signal can never target a PGID after the supervisor was reaped.
func (s *session) wait() {
	if s.outReader == nil {
		_ = s.cmd.Wait()
		return
	}
	copied := make(chan struct{})
	go func() { _, _ = io.Copy(s.output, s.outReader); close(copied) }()
	pid := s.cmd.Process.Pid
	for !s.reapOnce(pid) {
		time.Sleep(reapPollInterval)
	}
	// No Process.Release: it rewrites Pid (to -1), and a later group signal computed
	// from it would target the wrong process. The pidfd, if any, closes with the object.
	// With the whole group dead every write end is closed and the copy ends at EOF.
	// A process that escaped the group could hold the pipe: do not wait forever.
	select {
	case <-copied:
	case <-time.After(time.Second):
	}
	_ = s.outReader.Close()
	<-copied
}

func (s *session) reapOnce(pid int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for {
		var status syscall.WaitStatus
		wpid, err := syscall.Wait4(pid, &status, syscall.WNOHANG, nil)
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case err != nil: // ECHILD: nobody left to reap
			s.reaped = true
			return true
		case wpid == pid:
			s.reaped = true
			return true
		}
		return false
	}
}
