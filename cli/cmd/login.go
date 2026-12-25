package cmd

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"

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
	challenge := sha256.Sum256([]byte(verifier))
	page := client.AuthOrigin + "/v0/auth/cli?challenge=" + base64.RawURLEncoding.EncodeToString(challenge[:])
	fmt.Fprintf(stderr, "Sign in on this page, then paste the code here:\n\n  %s\n\n", page)
	_ = openBrowser(page)

	session, err := exchangeCode(ctx, client, verifier, cmd.InOrStdin(), stderr)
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

func exchangeCode(ctx context.Context, client api.Client, verifier string, stdin io.Reader, stderr io.Writer) (api.Session, error) {
	lines := bufio.NewScanner(stdin)
	for {
		fmt.Fprint(stderr, "Code: ")
		if !lines.Scan() {
			fmt.Fprintln(stderr)
			return api.Session{}, errors.Join(errors.New("no code entered"), lines.Err())
		}
		code := strings.TrimSpace(lines.Text())
		if code == "" {
			continue
		}
		session, err := client.ExchangeCode(ctx, verifier, code)
		if !api.IsCode(err, "CLI_CODE_WRONG") {
			return session, err
		}
		fmt.Fprintln(stderr, err)
	}
}

func newVerifier() string {
	random := make([]byte, 32)
	rand.Read(random)
	return base64.RawURLEncoding.EncodeToString(random)
}
