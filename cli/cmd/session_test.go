package cmd

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/brojyf/keysy/cli/internal/credential"
	"github.com/zalando/go-keyring"
)

const oldSessionWarning = "Warning: an earlier sign-in on this device can still be active. To end it, open Sessions in the Keysy dashboard.\n"

func TestRefreshWarnsAboutPlainTextToken(t *testing.T) {
	f := newFakeKeysy(t)
	f.expiresIn = 1
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	keyring.MockInitWithError(keyring.ErrSetDataTooBig)
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "did not save the sign-in: it is too large\n")
	expect(t, "whoami", exitOK, "sam@acme.dev\n", "as plain text")
}

func TestLogoutWarnsWhenTheSystemStoreFails(t *testing.T) {
	newFakeKeysy(t)
	keyring.MockInitWithError(errors.New("no system credential store"))
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	expect(t, "logout", exitOK, "Signed out\n", "Warning: could not check the system credential store for an older sign-in: no system credential store\n")
	expect(t, "whoami", exitNotSignedIn, "", "not signed in")
}

func TestSystemStoreGivesNoAnswer(t *testing.T) {
	f := newFakeKeysy(t)
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	keyring.MockInitWithError(credential.ErrNoAnswer)
	for _, command := range []string{"whoami", "logout"} {
		expect(t, command, exitError, "", "Error: read the token: the system credential store gave no answer in 60 seconds; unlock it and try again\n")
	}
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", " as plain text.\n"+oldSessionWarning)
	if !slices.Equal(f.active, []int{1, 2}) {
		t.Fatalf("active sessions = %v, want the old one and the new one", f.active)
	}
	expect(t, "whoami", exitOK, "sam@acme.dev\n", "")
}

func TestLoginWarnsWhenOldSessionLogoutFails(t *testing.T) {
	for _, test := range []struct {
		status int
		warn   bool
	}{
		{http.StatusServiceUnavailable, true},
		{http.StatusUnauthorized, false},
	} {
		t.Run(http.StatusText(test.status), func(t *testing.T) {
			f := newFakeKeysy(t)
			expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
			f.logoutError = test.status
			var stdout, stderr bytes.Buffer
			code := run(newRootCommand(), []string{"login"}, &stdout, &stderr)
			if code != exitOK || stdout.String() != "Signed in as sam@acme.dev\n" || strings.Contains(stderr.String(), oldSessionWarning) != test.warn {
				t.Fatalf("login = %d, stdout %q, stderr %q; want warning %t", code, stdout.String(), stderr.String(), test.warn)
			}
		})
	}
}

func TestLoginWithoutASystemStoreDoesNotWarnAboutAnEarlierSignIn(t *testing.T) {
	newFakeKeysy(t)
	keyring.MockInitWithError(errors.New("no system credential store"))
	var stderr bytes.Buffer
	if code := run(newRootCommand(), []string{"login"}, io.Discard, &stderr); code != exitOK || strings.Contains(stderr.String(), oldSessionWarning) {
		t.Fatalf("login = %d, stderr %q; want no warning about an earlier sign-in", code, stderr.String())
	}
}
