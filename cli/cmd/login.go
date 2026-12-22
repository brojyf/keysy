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
	"os"
	"os/exec"
	"runtime"
	"strings"
	"unicode"

	"github.com/brojyf/keysy/cli/internal/api"
	"github.com/spf13/cobra"
)

// openBrowser is a variable so that tests do not open a browser.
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
	dashboard, err := originFromEnv("KEYSY_DASHBOARD_URL", "https://dashboard.keysy.net")
	if err != nil {
		return err
	}

	// The browser gets only the hash, so the code works only with this process.
	verifier := newVerifier()
	challenge := sha256.Sum256([]byte(verifier))
	page := dashboard + "/cli?challenge=" + base64.RawURLEncoding.EncodeToString(challenge[:])
	fmt.Fprintf(stderr, "Sign in on this page, then paste the code here:\n\n  %s\n\n", page)
	_ = openBrowser(page) // The user can open the page by hand.

	token, err := exchangeCode(ctx, client, verifier, cmd.InOrStdin(), stderr)
	if err != nil {
		return err
	}
	oldToken, _ := store.Load(client.Origin)
	client.Token = token
	inFile, err := store.Save(client.Origin, token)
	if err != nil {
		// Nobody can use this token, so do not leave it active.
		return errors.Join(err, client.RevokeToken(ctx))
	}
	if inFile {
		fmt.Fprintf(stderr, "Warning: the system credential store is not available. The token is in %s as plain text.\n", store.Path)
	}
	if oldToken != "" {
		old := client
		old.Token = oldToken
		_ = old.RevokeToken(ctx) // The API deletes an unused token after 30 days.
	}

	email, err := client.Email(ctx)
	if err != nil {
		return fmt.Errorf("signed in, but could not load your account: %w", err)
	}
	fmt.Fprintf(cmd.OutOrStdout(), "Signed in as %s\n", email)
	return nil
}

// exchangeCode asks again after a wrong code. The API ends the login after too many.
func exchangeCode(ctx context.Context, client api.Client, verifier string, stdin io.Reader, stderr io.Writer) (string, error) {
	lines := bufio.NewScanner(stdin)
	for {
		fmt.Fprint(stderr, "Code: ")
		if !lines.Scan() {
			fmt.Fprintln(stderr)
			return "", errors.Join(errors.New("no code entered"), lines.Err())
		}
		code := strings.TrimSpace(lines.Text())
		if code == "" {
			continue
		}
		token, err := client.ExchangeCode(ctx, verifier, code, deviceName())
		if !api.IsCode(err, "CLI_CODE_WRONG") {
			return token, err
		}
		fmt.Fprintln(stderr, err)
	}
}

func newVerifier() string {
	random := make([]byte, 32)
	rand.Read(random) // Never fails.
	return base64.RawURLEncoding.EncodeToString(random)
}

// deviceName returns the host name in the form that the API accepts: 1 to 100 printable characters.
func deviceName() string {
	host, _ := os.Hostname()
	name := []rune(strings.TrimSpace(printable(host)))
	if len(name) == 0 {
		return "Unknown device"
	}
	return string(name[:min(len(name), 100)])
}

// printable removes control characters, which could change how the terminal or the dashboard shows the text.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, text)
}
