package cmd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"

	"github.com/brojyf/keysy/cli/internal/api"
	"github.com/brojyf/keysy/cli/internal/credential"
	"github.com/brojyf/keysy/cli/internal/project"
	"github.com/spf13/cobra"
)

var openBrowser = func(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

func newLoginCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Sign in to Keysy in the browser",
		Args:  usageArgs(cobra.NoArgs),
		RunE:  func(cmd *cobra.Command, _ []string) error { return login(cmd) },
	}
}

func login(cmd *cobra.Command) error {
	ctx, stderr := cmd.Context(), cmd.ErrOrStderr()
	client, store, err := newClient(stderr)
	if err != nil {
		return err
	}

	verifier := newVerifier()
	callback, err := openSignInPage(client, verifier, stderr)
	if err != nil {
		return err
	}
	session, err := completeSignIn(ctx, client, store, verifier, <-callback.results, stderr)
	callback.finish(err)
	if err != nil {
		return err
	}

	client.Token = session.AccessToken
	email, err := client.Email(ctx)
	if err != nil {
		return fmt.Errorf("signed in, but could not load your account: %w", err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Signed in as %s\n", email)
	if dir, err := os.Getwd(); err == nil {
		if _, err := project.Find(dir); errors.Is(err, project.ErrNotFound) {
			fmt.Fprintln(stderr, "Next, run `keysy init` in your project's directory.")
		}
	}
	return nil
}

func openSignInPage(client api.Client, verifier string, stderr io.Writer) (*callbackServer, error) {
	hash := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(hash[:])
	callback, err := startCallback(challenge, client.AuthOrigin+"/v0/auth/cli/done")
	if err != nil {
		return nil, fmt.Errorf("could not wait for the browser: %w", err)
	}
	page := fmt.Sprintf("%s/v0/auth/cli?challenge=%s&port=%d", client.AuthOrigin, challenge, callback.port)
	fmt.Fprintf(stderr, "Sign in on the page in your browser. If no page opened, open this one on this computer:\n\n  %s\n\nPress Ctrl+C to cancel.\n\n", page)
	_ = openBrowser(page)
	return callback, nil
}

func completeSignIn(ctx context.Context, client api.Client, store credential.Store, verifier string, result callbackResult, stderr io.Writer) (api.Session, error) {
	if result.err != nil {
		return api.Session{}, result.err
	}
	session, err := client.ExchangeCode(ctx, verifier, result.code)
	if err != nil {
		return api.Session{}, err
	}
	unlock, err := lockSession(ctx, store)
	if err != nil {
		return api.Session{}, errors.Join(err, client.Logout(ctx, session.RefreshToken))
	}
	defer unlock()
	old, err := loadSession(store, client.Origin)
	store.NoAnswer = errors.Is(err, credential.ErrNoAnswer)
	if err := saveSession(store, client.Origin, session); err != nil {
		return api.Session{}, errors.Join(err, client.Logout(ctx, session.RefreshToken))
	}
	logoutFailed := false
	if old.RefreshToken != "" {
		err := client.Logout(ctx, old.RefreshToken)
		logoutFailed = err != nil && !errors.Is(err, credential.ErrNotSignedIn)
	}
	if store.NoAnswer || logoutFailed {
		fmt.Fprintln(stderr, "Warning: an earlier sign-in on this device can still be active. To end it, open Sessions in the Keysy dashboard.")
	}
	return session, nil
}

func newVerifier() string {
	random := make([]byte, 32)
	rand.Read(random)
	return base64.RawURLEncoding.EncodeToString(random)
}
