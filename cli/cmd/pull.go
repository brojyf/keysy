package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/brojyf/keysy/cli/internal/dotenv"
	"github.com/brojyf/keysy/cli/internal/project"
	"github.com/spf13/cobra"
)

const pullHeader = "# Created by `keysy pull`, which replaces this file. Do not commit it.\n"

func newPullCommand() *cobra.Command {
	var output string
	var force bool
	command := &cobra.Command{
		Use:   "pull",
		Short: "Write the service's secrets to a .env file",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !force {
				if err := checkReplaceable(output); err != nil {
					return err
				}
			}
			values, err := projectSecrets(cmd.Context(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			content, err := dotenv.Format(values)
			if err != nil {
				return err
			}
			if err := writeAtomically(output, []byte(pullHeader+content)); err != nil {
				return err
			}
			if notIgnored(output) {
				fmt.Fprintf(cmd.ErrOrStderr(), "Warning: Git does not ignore %s. Add it to .gitignore.\n", output)
			}
			noun := "secrets"
			if len(values) == 1 {
				noun = "secret"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Wrote %d %s to %s\n", len(values), noun, output)
			return nil
		},
	}
	command.Flags().StringVarP(&output, "output", "o", ".env", "file to write")
	command.Flags().BoolVar(&force, "force", false, "replace a file that keysy did not create")
	return command
}

func projectSecrets(ctx context.Context, stderr io.Writer) (map[string]string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	config, err := project.Find(dir)
	if errors.Is(err, project.ErrNotFound) {
		return nil, fmt.Errorf("%w; run `keysy init` first", err)
	}
	if err != nil {
		return nil, err
	}
	client, err := signedInClient(ctx, stderr)
	if err != nil {
		return nil, err
	}
	return client.SecretValues(ctx, config.OrgID, config.ServiceID)
}

func checkReplaceable(path string) error {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(content, []byte(pullHeader)) {
		return fmt.Errorf("%s already exists and keysy did not create it; use --force to replace it", path)
	}
	return nil
}

func writeAtomically(path string, content []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(content)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func notIgnored(path string) bool {
	command := exec.Command("git", "check-ignore", "-q", "--", filepath.Base(path))
	command.Dir = filepath.Dir(path)
	var exit *exec.ExitError
	return errors.As(command.Run(), &exit) && exit.ExitCode() == 1
}
