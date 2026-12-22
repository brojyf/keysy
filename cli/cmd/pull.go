package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/brojyf/keysy/cli/internal/atomicfile"
	"github.com/brojyf/keysy/cli/internal/dotenv"
	"github.com/brojyf/keysy/cli/internal/project"
	"github.com/spf13/cobra"
)

// pullHeader marks files that pull may replace.
const pullHeader = "# Created by `keysy pull`, which replaces this file. Do not commit it.\n"

func newPullCommand() *cobra.Command {
	var output string
	var force bool
	command := &cobra.Command{
		Use:   "pull",
		Short: "Write the folder's secrets to a .env file",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !force {
				if err := checkReplaceable(output); err != nil {
					return err
				}
			}
			values, err := projectSecrets(cmd.Context())
			if err != nil {
				return err
			}
			content, err := dotenv.Format(values)
			if err != nil {
				return err
			}
			if err := atomicfile.Write(output, []byte(pullHeader+content)); err != nil {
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

// projectSecrets returns the secrets of the folder that this directory is linked to.
func projectSecrets(ctx context.Context) (map[string]string, error) {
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
	client, _, err := signedInClient()
	if err != nil {
		return nil, err
	}
	return client.Secrets(ctx, config.OrgID, config.Folder)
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

// notIgnored reports whether path is in a Git repository that does not ignore it.
func notIgnored(path string) bool {
	command := exec.Command("git", "check-ignore", "-q", "--", filepath.Base(path))
	command.Dir = filepath.Dir(path)
	var exit *exec.ExitError
	// Git returns 1 when the path is not ignored, and 128 outside a repository.
	return errors.As(command.Run(), &exit) && exit.ExitCode() == 1
}
