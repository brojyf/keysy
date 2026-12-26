//go:build !windows

package cmd

import (
	"fmt"
	"syscall"
)

func replaceProcess(path string, args, env []string) error {
	return fmt.Errorf("run %s: %w", args[0], syscall.Exec(path, args, env))
}
