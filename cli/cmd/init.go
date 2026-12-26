package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/brojyf/keysy/cli/internal/api"
	"github.com/brojyf/keysy/cli/internal/project"
	"github.com/spf13/cobra"
)

func newInitCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Link this directory to a Keysy service",
		Args:  usageArgs(cobra.NoArgs),
		RunE:  func(cmd *cobra.Command, _ []string) error { return initProject(cmd) },
	}
}

func initProject(cmd *cobra.Command) error {
	client, err := signedInClient(cmd.Context(), cmd.ErrOrStderr())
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
	services, err := client.Services(cmd.Context(), orgs[org].ID)
	if err != nil {
		return err
	}
	services = slices.DeleteFunc(services, func(s api.Service) bool { return !s.CanRead })
	if len(services) == 0 {
		return fmt.Errorf("you cannot read any service in %s; ask the Owner or an Admin to assign one to you", printable(names[org]))
	}
	names = names[:0:0]
	for _, service := range services {
		names = append(names, service.Name)
	}
	service, err := choose(lines, stderr, "Service", names)
	if err != nil {
		return err
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := project.Save(dir, project.Config{OrgID: orgs[org].ID, ServiceID: services[service].ID}); err != nil {
		return err
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Linked this directory to %s in %s\n", printable(services[service].Name), printable(orgs[org].Name))
	return nil
}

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

func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, text)
}
