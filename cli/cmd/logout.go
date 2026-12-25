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
			client, store, err := newClient(cmd.ErrOrStderr())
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
			systemStoreErr, err := store.Delete(client.Origin)
			if err != nil {
				return err
			}
			if systemStoreErr != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "Warning: could not check the system credential store for an older sign-in: %v\n", systemStoreErr)
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Signed out")
			return nil
		},
	}
}
