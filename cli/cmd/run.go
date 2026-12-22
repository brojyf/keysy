package cmd

import (
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"
)

// execute is a variable because on Unix it replaces the process, which would end the tests.
var execute = replaceProcess

func newRunCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "run -- <command> [arguments]",
		Short:   "Run a command with the folder's secrets as environment variables",
		Example: "  keysy run -- npm start",
		Args:    usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Find the command before the secrets can change PATH.
			path, err := exec.LookPath(args[0])
			if err != nil {
				return err
			}
			values, err := projectSecrets(cmd.Context())
			if err != nil {
				return err
			}
			return execute(path, args, withSecrets(os.Environ(), values))
		},
	}
	// Flags after the command name belong to that command.
	command.Flags().SetInterspersed(false)
	return command
}

// withSecrets replaces variables that have the same name as a secret.
func withSecrets(environ []string, values map[string]string) []string {
	env := make([]string, 0, len(environ)+len(values))
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if _, replaced := values[name]; !replaced {
			env = append(env, entry)
		}
	}
	for key, value := range values {
		env = append(env, key+"="+value)
	}
	return env
}
