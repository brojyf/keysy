package cmd

import (
	"errors"
	"fmt"

	"github.com/brojyf/keysy/cli/internal/credential"
	"github.com/spf13/cobra"
)

func newLogoutCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "Sign out of Keysy on this device",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, store, err := signedInClient()
			if err != nil {
				return err
			}
			// Keep the token if the API cannot revoke it, so that the user can try again.
			if err := client.RevokeToken(cmd.Context()); err != nil && !errors.Is(err, credential.ErrNotSignedIn) {
				return fmt.Errorf("you are still signed in: %w", err)
			}
			if err := store.Delete(client.Origin); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Signed out")
			return nil
		},
	}
}
