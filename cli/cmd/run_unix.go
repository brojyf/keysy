//go:build !windows

package cmd

import (
	"fmt"
	"syscall"
)

// replaceProcess turns this process into the command, so signals and the exit code need no handling.
func replaceProcess(path string, args, env []string) error {
	return fmt.Errorf("run %s: %w", args[0], syscall.Exec(path, args, env))
}
