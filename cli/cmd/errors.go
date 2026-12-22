package cmd

import (
	"errors"
	"fmt"

	"github.com/brojyf/keysy/cli/internal/credential"
	"github.com/spf13/cobra"
)

// Scripts depend on these exit codes. Do not change them. README.md lists them.
const (
	exitOK          = 0
	exitError       = 1
	exitUsage       = 2
	exitNotSignedIn = 4
)

// usageError is a mistake in the command line, such as an unknown flag.
type usageError struct {
	err     error
	command string
}

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

// usageArgs reports an argument mistake as a usageError.
func usageArgs(check cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := check(cmd, args); err != nil {
			return usageError{err, cmd.CommandPath()}
		}
		return nil
	}
}

func exitCode(err error) int {
	var usage usageError
	switch {
	case err == nil:
		return exitOK
	case errors.As(err, &usage):
		return exitUsage
	case errors.Is(err, credential.ErrNotSignedIn):
		return exitNotSignedIn
	default:
		return exitError
	}
}

func errorMessage(err error) string {
	message := fmt.Sprintf("Error: %v", err)
	var usage usageError
	switch {
	case errors.As(err, &usage):
		message += fmt.Sprintf("\nRun `%s --help` for usage.", usage.command)
	case errors.Is(err, credential.ErrNotSignedIn):
		message += "\nRun `keysy login` to sign in."
	}
	return message
}
