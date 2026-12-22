// Package cmd defines the keysy commands.
package cmd

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

// version is set at release time with -ldflags "-X github.com/brojyf/keysy/cli/cmd.version=1.2.3".
var version = "dev"

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:     "keysy",
		Short:   "Use Keysy secrets from the terminal",
		Version: version,
		// Execute prints errors, so Cobra must not print them too.
		SilenceErrors: true,
		SilenceUsage:  true,
		// Without Args and RunE, Cobra reports an unknown command as an ordinary error.
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	// Subcommands inherit this function.
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usageError{err, cmd.CommandPath()}
	})
	root.AddCommand(newLoginCommand(), newLogoutCommand(), newWhoamiCommand(), newInitCommand(), newPullCommand(), newRunCommand())
	return root
}

// Execute runs keysy and returns the exit code. Results go to stdout and errors go to stderr.
func Execute(args []string, stdout, stderr io.Writer) int {
	return run(newRootCommand(), args, stdout, stderr)
}

func run(root *cobra.Command, args []string, stdout, stderr io.Writer) int {
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	err := root.Execute()
	if err != nil {
		fmt.Fprintln(stderr, errorMessage(err))
	}
	return exitCode(err)
}
