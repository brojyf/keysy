package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/brojyf/keysy/cli/internal/project"
	"github.com/spf13/cobra"
)

func newInitCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Link this directory to a Keysy folder",
		Args:  usageArgs(cobra.NoArgs),
		RunE:  func(cmd *cobra.Command, _ []string) error { return initProject(cmd) },
	}
}

func initProject(cmd *cobra.Command) error {
	client, _, err := signedInClient()
	if err != nil {
		return err
	}
	orgs, err := client.Orgs(cmd.Context())
	if err != nil {
		return err
	}
	if len(orgs) == 0 {
		return errors.New("you have no organizations; create one in the dashboard")
	}
	names := make([]string, len(orgs))
	for i, org := range orgs {
		names[i] = org.Name
	}
	lines, stderr := bufio.NewScanner(cmd.InOrStdin()), cmd.ErrOrStderr()
	org, err := choose(lines, stderr, "Organization", names)
	if err != nil {
		return err
	}
	folders, err := client.Folders(cmd.Context(), orgs[org].ID)
	if err != nil {
		return err
	}
	if len(folders) == 0 {
		return fmt.Errorf("%s has no secrets; add one in the dashboard", printable(names[org]))
	}
	folder, err := choose(lines, stderr, "Folder", folders)
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := project.Save(dir, project.Config{OrgID: orgs[org].ID, Folder: folders[folder]}); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Linked this directory to %s in %s\n", printable(folders[folder]), printable(names[org]))
	return nil
}

// choose returns the index of the selected option. It does not ask when there is only one.
func choose(lines *bufio.Scanner, stderr io.Writer, label string, options []string) (int, error) {
	if len(options) == 1 {
		return 0, nil
	}
	for i, option := range options {
		fmt.Fprintf(stderr, "%3d  %s\n", i+1, printable(option))
	}
	for {
		fmt.Fprintf(stderr, "%s [1-%d]: ", label, len(options))
		if !lines.Scan() {
			fmt.Fprintln(stderr)
			return 0, errors.Join(errors.New("nothing selected"), lines.Err())
		}
		if n, err := strconv.Atoi(strings.TrimSpace(lines.Text())); err == nil && n >= 1 && n <= len(options) {
			return n - 1, nil
		}
	}
}
