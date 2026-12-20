//go:build windows

package ssm

import (
	"fmt"
	"os"
)

// RunSupervisor is unsupported on Windows, where the CLI is started directly.
func RunSupervisor(args []string) int {
	fmt.Fprintln(os.Stderr, "ssm supervisor: not supported on this platform")
	return 2
}
