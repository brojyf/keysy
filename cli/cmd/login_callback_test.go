package cmd

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"
)

func (f *fakeKeysy) browse(t *testing.T, visits ...func(state string) url.Values) (responses func() []*http.Response) {
	t.Helper()
	var received []*http.Response
	var group sync.WaitGroup
	t.Cleanup(group.Wait)
	openBrowser = func(page string) error {
		f.page = page
		query, err := url.Parse(page)
		if err != nil || query.Query().Get("port") == "" {
			t.Errorf("the browser page %q has no port", page)
			return nil
		}
		group.Go(func() {
			client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			for _, visit := range visits {
				callback := "http://127.0.0.1:" + query.Query().Get("port") + "/callback?" + visit(query.Query().Get("challenge")).Encode()
				response, err := client.Get(callback)
				if err != nil {
					t.Errorf("callback: %v", err)
					return
				}
				response.Body.Close()
				f.mu.Lock()
				received = append(received, response)
				f.mu.Unlock()
			}
		})
		return nil
	}
	return func() []*http.Response { group.Wait(); return received }
}

func sendCode(code string) func(string) url.Values {
	return func(state string) url.Values { return url.Values{"state": {state}, "code": {code}} }
}

func expectDonePage(t *testing.T, responses []*http.Response, results ...string) {
	t.Helper()
	if len(responses) != len(results) {
		t.Fatalf("browser responses = %d, want %d", len(responses), len(results))
	}
	for i, response := range responses {
		if location := response.Header.Get("Location"); response.StatusCode != http.StatusFound || !strings.HasSuffix(location, "/v0/auth/cli/done?result="+results[i]) {
			t.Errorf("browser response %d = %d %q, want a redirect with the result %s", i, response.StatusCode, location, results[i])
		}
	}
}

func TestLoginReceivesTheCodeFromTheBrowser(t *testing.T) {
	f := newFakeKeysy(t)
	responses := f.browse(t, sendCode(goodCode))
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "&port=")
	expectDonePage(t, responses(), "signed-in")
	if len(f.active) != 1 {
		t.Fatalf("active sessions = %v, want 1", f.active)
	}
}

func TestLoginIgnoresOtherPages(t *testing.T) {
	f := newFakeKeysy(t)
	responses := f.browse(t,
		func(string) url.Values { return url.Values{"state": {"other"}, "error": {"access_denied"}} },
		func(string) url.Values { return url.Values{"code": {goodCode}} },
		sendCode(goodCode),
	)
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	for i, response := range responses()[:2] {
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("request %d without the state = %d, want 404", i, response.StatusCode)
		}
	}
}

func TestLoginStopsWhenTheUserCancels(t *testing.T) {
	f := newFakeKeysy(t)
	responses := f.browse(t, func(state string) url.Values { return url.Values{"state": {state}, "error": {"access_denied"}} })
	expect(t, "login", exitError, "", "Press Ctrl+C to cancel.\n\nError: sign-in was canceled")
	expectDonePage(t, responses(), "canceled")
	expect(t, "whoami", exitNotSignedIn, "", "not signed in")
}

func TestLoginFailsWhenGoogleFails(t *testing.T) {
	f := newFakeKeysy(t)
	responses := f.browse(t, func(state string) url.Values { return url.Values{"state": {state}, "error": {"server_error"}} })
	expect(t, "login", exitError, "", "Error: Google did not complete the sign-in; run `keysy login` again")
	expectDonePage(t, responses(), "failed")
}

func TestLoginWaitsForThePrintedPageWhenNoBrowserOpens(t *testing.T) {
	newFakeKeysy(t)
	visit := openBrowser
	openBrowser = func(page string) error { return errors.Join(visit(page), errors.New("no browser")) }
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "&port=")
}

func TestLoginShowsAFailureWhenTheSignInIsNotSaved(t *testing.T) {
	f := newFakeKeysy(t)
	responses := f.browse(t, sendCode(goodCode))
	keyring.MockInitWithError(errors.New("no system credential store"))
	notADirectory := filepath.Join(t.TempDir(), "file")
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, notADirectory)
	}
	if err := os.WriteFile(notADirectory, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	expect(t, "login", exitError, "", "Error: mkdir "+notADirectory)
	expectDonePage(t, responses(), "failed")
	if len(f.active) != 0 {
		t.Fatalf("active sessions = %v, want none", f.active)
	}
}
