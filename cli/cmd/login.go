package cmd

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"

	"github.com/brojyf/keysy/cli/internal/api"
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
	client, store, err := newClient()
	if err != nil {
		return err
	}

	verifier := newVerifier()
	session, err := signIn(ctx, client, verifier, cmd.InOrStdin(), stderr)
	if err != nil {
		return err
	}
	client.Token = session.AccessToken
	unlock, err := lockSession(ctx, store)
	if err != nil {
		return errors.Join(err, client.Logout(ctx, session.RefreshToken))
	}
	defer unlock()
	old, _ := loadSession(store, client.Origin)
	inFile, err := saveSession(store, client.Origin, session)
	if err != nil {
		return errors.Join(err, client.Logout(ctx, session.RefreshToken))
	}
	if inFile {
		fmt.Fprintf(stderr, "Warning: the system credential store is not available. The sign-in is in %s as plain text.\n", store.Path)
	}
	if old.RefreshToken != "" {
		_ = client.Logout(ctx, old.RefreshToken)
	}

	email, err := client.Email(ctx)
	if err != nil {
		return fmt.Errorf("signed in, but could not load your account: %w", err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Signed in as %s\n", email)
	return nil
}

func signIn(ctx context.Context, client api.Client, verifier string, stdin io.Reader, stderr io.Writer) (api.Session, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	hash := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(hash[:])
	page := client.AuthOrigin + "/v0/auth/cli?challenge=" + challenge
	fmt.Fprintf(stderr, "Sign in on the page in your browser. If no page opened, open this one and paste the code here:\n\n  %s\n\n", page)

	codes := make(chan signInCode)
	browserOpen := false
	port, stop, err := startCallback(challenge, client.AuthOrigin+"/v0/auth/cli/done", codes)
	if err == nil {
		defer stop()
		browserOpen = openBrowser(fmt.Sprintf("%s&port=%d", page, port)) == nil
	}
	go readPastedCodes(ctx, stdin, codes, browserOpen)
	return exchangeCode(ctx, client, verifier, codes, stderr)
}

func newVerifier() string {
	random := make([]byte, 32)
	rand.Read(random)
	return base64.RawURLEncoding.EncodeToString(random)
}
