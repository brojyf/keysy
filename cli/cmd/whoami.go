package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newWhoamiCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show the signed-in account",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := signedInClient(cmd.Context(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			email, err := client.Email(cmd.Context())
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), email)
			return nil
		},
	}
}
