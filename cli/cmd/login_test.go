package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"
)

const goodCode = "WDJB-MJHT"

// fakeAPI accepts goodCode with the verifier of the opened page, and issues token-1, token-2, and so on.
type fakeAPI struct {
	*httptest.Server
	page        string // The page that login opened.
	issued      int
	active      []string // Tokens that work.
	exchanges   int
	unavailable bool
	orgs        string
	folders     string
	secrets     map[string]string // The values in production/api of org-2.
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, home)
	}
	f := &fakeAPI{}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	t.Setenv("KEYSY_API_URL", strings.Replace(f.URL, "127.0.0.1", "localhost", 1))
	t.Setenv("KEYSY_DASHBOARD_URL", "")
	original := openBrowser
	openBrowser = func(page string) error { f.page = page; return errors.New("no browser") }
	t.Cleanup(func() { openBrowser = original })
	return f
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, code string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": code + " message"}})
	}
	if f.unavailable {
		http.Error(w, "<html>Bad gateway</html>", http.StatusBadGateway)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/v0/cli/token" {
		f.exchanges++
		var body struct{ CodeVerifier, Code, DeviceName string }
		json.NewDecoder(r.Body).Decode(&body)
		page, _ := url.Parse(f.page)
		hash := sha256.Sum256([]byte(body.CodeVerifier))
		switch {
		case r.Header.Get("Authorization") != "" || body.DeviceName == "" || base64.RawURLEncoding.EncodeToString(hash[:]) != page.Query().Get("challenge"):
			fail(400, "INVALID_REQUEST")
		case f.exchanges > 5:
			fail(404, "CLI_LOGIN_NOT_FOUND")
		case body.Code != goodCode:
			fail(400, "CLI_CODE_WRONG")
		default:
			f.issued++
			token := "token-" + string(rune('0'+f.issued))
			f.active = append(f.active, token)
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(map[string]string{"token": token})
		}
		return
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	switch {
	case !slices.Contains(f.active, token):
		fail(401, "UNAUTHENTICATED")
	case r.Method == http.MethodDelete && r.URL.Path == "/v0/cli/token":
		f.active = slices.DeleteFunc(f.active, func(active string) bool { return active == token })
		w.WriteHeader(204)
	case r.Method == http.MethodGet && r.URL.Path == "/v0/me":
		json.NewEncoder(w).Encode(map[string]string{"email": "sam@acme.dev"})
	case r.URL.Path == "/v0/orgs":
		io.WriteString(w, f.orgs)
	case r.URL.Path == "/v0/orgs/org-2/secrets":
		io.WriteString(w, f.folders)
	case r.URL.Path == "/v0/orgs/org-2/secrets/values" && r.URL.Query().Get("folder") == "production/api":
		json.NewEncoder(w).Encode(map[string]any{"values": f.secrets})
	default:
		fail(404, "NOT_FOUND")
	}
}

// expect runs keysy and checks the exit code, all of stdout, and a part of stderr.
func expect(t *testing.T, command, stdin string, code int, wantOut, wantErr string) {
	t.Helper()
	expectArgs(t, []string{command}, stdin, code, wantOut, wantErr)
}

func expectArgs(t *testing.T, args []string, stdin string, code int, wantOut, wantErr string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := newRootCommand()
	root.SetIn(strings.NewReader(stdin))
	if got := run(root, args, &stdout, &stderr); got != code || stdout.String() != wantOut || !strings.Contains(stderr.String(), wantErr) {
		t.Fatalf("%v = %d, stdout %q, stderr %q; want %d, %q, %q", args, got, stdout.String(), stderr.String(), code, wantOut, wantErr)
	}
	if strings.Contains(stdout.String()+stderr.String(), "token-") {
		t.Fatalf("%s printed a token", args)
	}
}

func TestLoginWhoamiLogout(t *testing.T) {
	f := newFakeAPI(t)
	expect(t, "whoami", "", exitNotSignedIn, "", "Run `keysy login` to sign in.")
	expect(t, "login", "\n "+goodCode+" \r\n", exitOK, "Signed in as sam@acme.dev\n", "https://dashboard.keysy.net/cli?challenge=")
	expect(t, "whoami", "", exitOK, "sam@acme.dev\n", "")
	expect(t, "logout", "", exitOK, "Signed out\n", "")
	if len(f.active) != 0 {
		t.Fatalf("active tokens after logout = %v", f.active)
	}
	expect(t, "logout", "", exitNotSignedIn, "", "not signed in")
}

func TestLoginAsksAgainAfterWrongCode(t *testing.T) {
	newFakeAPI(t)
	expect(t, "login", "WRONG\n"+goodCode+"\n", exitOK, "Signed in as sam@acme.dev\n", "CLI_CODE_WRONG message\nCode: ")
}

func TestLoginStops(t *testing.T) {
	for _, test := range []struct {
		name, stdin string
		unavailable bool
		stderr      string
	}{
		{"no code", "", false, "no code entered"},
		{"too many wrong codes", strings.Repeat("WRONG\n", 9), false, "CLI_LOGIN_NOT_FOUND message"},
		{"API unavailable", goodCode + "\n", true, "the Keysy API returned HTTP 502"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFakeAPI(t)
			f.unavailable = test.unavailable
			expect(t, "login", test.stdin, exitError, "", test.stderr)
			expect(t, "whoami", "", exitNotSignedIn, "", "not signed in")
		})
	}
}

func TestLoginRevokesTheOldToken(t *testing.T) {
	f := newFakeAPI(t)
	for range 2 {
		expect(t, "login", goodCode+"\n", exitOK, "Signed in as sam@acme.dev\n", "")
	}
	if !slices.Equal(f.active, []string{"token-2"}) {
		t.Fatalf("active tokens = %v, want only token-2", f.active)
	}
}

func TestLoginWarnsAboutPlainTextToken(t *testing.T) {
	newFakeAPI(t)
	keyring.MockInitWithError(errors.New("no system credential store"))
	expect(t, "login", goodCode+"\n", exitOK, "Signed in as sam@acme.dev\n", "Warning: the system credential store is not available.")
	expect(t, "whoami", "", exitOK, "sam@acme.dev\n", "")
}

func TestRevokedToken(t *testing.T) {
	f := newFakeAPI(t)
	expect(t, "login", goodCode+"\n", exitOK, "Signed in as sam@acme.dev\n", "")
	f.active = nil
	expect(t, "whoami", "", exitNotSignedIn, "", "expired or was revoked")
	expect(t, "logout", "", exitOK, "Signed out\n", "")
}

func TestLogoutKeepsTheTokenWhenRevokeFails(t *testing.T) {
	f := newFakeAPI(t)
	expect(t, "login", goodCode+"\n", exitOK, "Signed in as sam@acme.dev\n", "")
	f.unavailable = true
	expect(t, "logout", "", exitError, "", "you are still signed in")
	f.unavailable = false
	expect(t, "whoami", "", exitOK, "sam@acme.dev\n", "")
}

func TestInvalidOrigins(t *testing.T) {
	newFakeAPI(t)
	for _, origin := range []string{"http://api.keysy.net", "https://api.keysy.net/v0", "https://user@api.keysy.net", "https://api.keysy.net?x=1", "api.keysy.net"} {
		t.Setenv("KEYSY_API_URL", origin)
		expect(t, "whoami", "", exitError, "", "KEYSY_API_URL: ")
	}
}
