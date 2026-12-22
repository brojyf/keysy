package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
)

// replaceProcess runs the command and exits with its exit code, because Windows cannot replace a process.
func replaceProcess(path string, args, env []string) error {
	command := exec.Command(path, args[1:]...)
	command.Env = env
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	// Ctrl+C reaches the command too. Let it decide when to stop.
	signal.Ignore(os.Interrupt)
	err := command.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return fmt.Errorf("run %s: %w", args[0], err)
	}
	os.Exit(command.ProcessState.ExitCode())
	return nil
}
