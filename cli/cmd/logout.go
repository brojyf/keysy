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
			ctx := cmd.Context()
			client, store, err := newClient()
			if err != nil {
				return err
			}
			unlock, err := lockSession(ctx, store)
			if err != nil {
				return err
			}
			defer unlock()
			saved, err := loadSession(store, client.Origin)
			if err != nil {
				return err
			}
			if err := client.Logout(ctx, saved.RefreshToken); err != nil && !errors.Is(err, credential.ErrNotSignedIn) {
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
