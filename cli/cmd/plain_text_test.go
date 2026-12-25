package cmd

import (
	"errors"
	"testing"

	"github.com/zalando/go-keyring"
)

func TestRefreshWarnsAboutPlainTextToken(t *testing.T) {
	f := newFakeKeysy(t)
	f.expiresIn = 1
	expect(t, "login", goodCode+"\n", exitOK, "Signed in as sam@acme.dev\n", "")
	keyring.MockInitWithError(errors.New("data passed to Set was too big"))
	expect(t, "login", goodCode+"\n", exitOK, "Signed in as sam@acme.dev\n", "data passed to Set was too big")
	expect(t, "whoami", "", exitOK, "sam@acme.dev\n", "as plain text")
}

func TestLogoutWarnsWhenTheSystemStoreFails(t *testing.T) {
	newFakeKeysy(t)
	keyring.MockInitWithError(errors.New("no system credential store"))
	expect(t, "login", goodCode+"\n", exitOK, "Signed in as sam@acme.dev\n", "")
	expect(t, "logout", "", exitOK, "Signed out\n", "Warning: could not check the system credential store for an older sign-in: no system credential store\n")
	expect(t, "whoami", "", exitNotSignedIn, "", "not signed in")
}
