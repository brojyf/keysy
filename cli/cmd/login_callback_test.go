package cmd

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func (f *fakeKeysy) browse(t *testing.T, visits ...func(state string) url.Values) (responses func() []*http.Response) {
	t.Helper()
	var received []*http.Response
	var group sync.WaitGroup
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
				received = append(received, response)
			}
		})
		return nil
	}
	return func() []*http.Response { group.Wait(); return received }
}

func sendCode(code string) func(string) url.Values {
	return func(state string) url.Values { return url.Values{"state": {state}, "code": {code}} }
}

func TestLoginReceivesTheCodeFromTheBrowser(t *testing.T) {
	f := newFakeKeysy(t)
	responses := f.browse(t, sendCode(goodCode))
	expect(t, "login", "", exitOK, "Signed in as sam@acme.dev\n", "Code: \n")
	if got := responses(); len(got) != 1 || got[0].StatusCode != http.StatusFound || !strings.HasSuffix(got[0].Header.Get("Location"), "/v0/auth/cli/done") {
		t.Fatalf("browser responses = %v, want a redirect to the done page", got)
	}
	if len(f.active) != 1 {
		t.Fatalf("active sessions = %v, want 1", f.active)
	}
}

func TestLoginIgnoresOtherPages(t *testing.T) {
	f := newFakeKeysy(t)
	responses := f.browse(t,
		func(string) url.Values { return url.Values{"state": {"other"}, "error": {"access_denied"}} },
		func(string) url.Values { return url.Values{"code": {goodCode}} },
		sendCode("WRONG"),
		sendCode(goodCode),
	)
	expect(t, "login", "", exitOK, "Signed in as sam@acme.dev\n", "CLI_CODE_WRONG message")
	for i, response := range responses()[:2] {
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("request %d without the state = %d, want 404", i, response.StatusCode)
		}
	}
}

func TestLoginStopsWhenTheUserCancels(t *testing.T) {
	f := newFakeKeysy(t)
	f.browse(t, func(state string) url.Values { return url.Values{"state": {state}, "error": {"access_denied"}} })
	expect(t, "login", "", exitError, "", "sign-in was canceled")
	expect(t, "whoami", "", exitNotSignedIn, "", "not signed in")
}

func TestLoginAcceptsAPastedCodeWhileTheBrowserIsOpen(t *testing.T) {
	f := newFakeKeysy(t)
	f.browse(t)
	expect(t, "login", goodCode+"\n", exitOK, "Signed in as sam@acme.dev\n", "Code: ")
}
