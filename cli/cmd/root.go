package cmd

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

var version = "dev"

func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "keysy",
		Short:         "Use Keysy secrets from the terminal",
		Version:       version,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          usageArgs(cobra.NoArgs),
		RunE:          func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usageError{err, cmd.CommandPath()}
	})
	root.AddCommand(newLoginCommand(), newLogoutCommand(), newWhoamiCommand(), newInitCommand(), newPullCommand(), newRunCommand())
	root.InitDefaultCompletionCmd()
	completion, _, _ := root.Find([]string{"completion"})
	completion.Args = usageArgs(completion.Args)
	completion.RunE = root.RunE
	for _, shell := range completion.Commands() {
		shell.Args = usageArgs(shell.Args)
	}
	return root
}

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
