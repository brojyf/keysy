package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/zalando/go-keyring"
)

const goodCode = "sealed-code"

type fakeKeysy struct {
	*httptest.Server
	mu          sync.Mutex
	page        string
	issued      int
	expiresIn   int
	access      map[string]int
	refresh     map[string]int
	used        map[string]bool
	active      []int
	refreshes   int
	unavailable bool
	logoutError int
	orgs        string
	services    string
	secrets     map[string]string
	secretError string
}

func newFakeKeysy(t *testing.T) *fakeKeysy {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, home)
	}
	f := &fakeKeysy{expiresIn: 3600, access: map[string]int{}, refresh: map[string]int{}, used: map[string]bool{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	origin := strings.Replace(f.URL, "127.0.0.1", "localhost", 1)
	t.Setenv("KEYSY_API_URL", origin)
	t.Setenv("KEYSY_AUTH_URL", origin)
	original := openBrowser
	t.Cleanup(func() { openBrowser = original })
	f.browse(t, sendCode(goodCode))
	return f
}

func (f *fakeKeysy) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fail := func(status int, code string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": code + " message"}})
	}
	issue := func(session int) {
		f.issued++
		access, refresh := fmt.Sprintf("token-a%d", f.issued), fmt.Sprintf("token-r%d", f.issued)
		f.access[access], f.refresh[refresh] = session, session
		json.NewEncoder(w).Encode(map[string]any{"accessToken": access, "refreshToken": refresh, "expiresIn": f.expiresIn})
	}
	if f.unavailable {
		http.Error(w, "<html>Bad gateway</html>", http.StatusBadGateway)
		return
	}
	var body struct{ CodeVerifier, Code, RefreshToken string }
	json.NewDecoder(r.Body).Decode(&body)
	end := func(session int) {
		f.active = slices.DeleteFunc(f.active, func(id int) bool { return id == session })
	}
	if !strings.HasPrefix(r.URL.Path, "/v0/auth/") && !slices.Contains(f.active, f.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]) {
		fail(401, "UNAUTHENTICATED")
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /v0/auth/cli/token":
		page, _ := url.Parse(f.page)
		hash := sha256.Sum256([]byte(body.CodeVerifier))
		if base64.RawURLEncoding.EncodeToString(hash[:]) != page.Query().Get("challenge") || body.Code != goodCode {
			fail(400, "CLI_CODE_WRONG")
			return
		}
		session := f.issued + 1
		f.active = append(f.active, session)
		issue(session)
	case "POST /v0/auth/cli/refresh":
		f.refreshes++
		session := f.refresh[body.RefreshToken]
		if f.used[body.RefreshToken] {
			end(session)
		}
		if !slices.Contains(f.active, session) {
			fail(401, "SESSION_EXPIRED")
			return
		}
		f.used[body.RefreshToken] = true
		issue(session)
	case "POST /v0/auth/cli/logout":
		if f.logoutError != 0 {
			fail(f.logoutError, "LOGOUT_FAILED")
			return
		}
		end(f.refresh[body.RefreshToken])
		w.WriteHeader(204)
	case "GET /v0/me":
		json.NewEncoder(w).Encode(map[string]string{"email": "sam@acme.dev"})
	case "GET /v0/orgs":
		io.WriteString(w, f.orgs)
	case "GET /v0/orgs/org-2/services":
		io.WriteString(w, f.services)
	case "GET /v0/orgs/org-2/secret-values":
		switch {
		case r.URL.RawQuery != "serviceId=service-3":
			fail(404, "SERVICE_NOT_FOUND")
		case f.secretError != "":
			fail(409, f.secretError)
		default:
			json.NewEncoder(w).Encode(map[string]any{"values": f.secrets})
		}
	default:
		fail(404, "NOT_FOUND")
	}
}

func expect(t *testing.T, command string, code int, wantOut, wantErr string) {
	t.Helper()
	expectArgs(t, []string{command}, code, wantOut, wantErr)
}

func expectArgs(t *testing.T, args []string, code int, wantOut, wantErr string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if got := run(newRootCommand(), args, &stdout, &stderr); got != code || stdout.String() != wantOut || !strings.Contains(stderr.String(), wantErr) {
		t.Fatalf("%v = %d, stdout %q, stderr %q; want %d, %q, %q", args, got, stdout.String(), stderr.String(), code, wantOut, wantErr)
	}
	if strings.Contains(stdout.String()+stderr.String(), "token-") {
		t.Fatalf("%s printed a token", args)
	}
}

func TestLoginWhoamiLogout(t *testing.T) {
	f := newFakeKeysy(t)
	expect(t, "whoami", exitNotSignedIn, "", "Run `keysy login` to sign in.")
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "/v0/auth/cli?challenge=")
	expect(t, "whoami", exitOK, "sam@acme.dev\n", "")
	expect(t, "logout", exitOK, "Signed out\n", "")
	if len(f.active) != 0 {
		t.Fatalf("active sessions after logout = %v", f.active)
	}
	expect(t, "logout", exitNotSignedIn, "", "not signed in")
}

func TestLoginStops(t *testing.T) {
	for _, test := range []struct {
		name, code  string
		unavailable bool
		stderr      string
	}{
		{"wrong code", "WRONG", false, "CLI_CODE_WRONG message"},
		{"API unavailable", goodCode, true, "the Keysy API returned HTTP 502"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newFakeKeysy(t)
			f.unavailable = test.unavailable
			responses := f.browse(t, sendCode(test.code))
			expect(t, "login", exitError, "", test.stderr)
			expectDonePage(t, responses(), "failed")
			expect(t, "whoami", exitNotSignedIn, "", "not signed in")
		})
	}
}

func TestLoginEndsTheOldSession(t *testing.T) {
	f := newFakeKeysy(t)
	for range 2 {
		expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	}
	if !slices.Equal(f.active, []int{2}) {
		t.Fatalf("active sessions = %v, want only 2", f.active)
	}
}

func TestLoginWarnsAboutPlainTextToken(t *testing.T) {
	newFakeKeysy(t)
	keyring.MockInitWithError(errors.New("no system credential store"))
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "Warning: the system credential store did not save the sign-in: no system credential store\nThe sign-in is in ")
	expect(t, "whoami", exitOK, "sam@acme.dev\n", "")
}

func TestRevokedSession(t *testing.T) {
	f := newFakeKeysy(t)
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	f.active = nil
	expect(t, "whoami", exitNotSignedIn, "", "expired or was revoked")
	expect(t, "logout", exitOK, "Signed out\n", "")
}

func TestLogoutKeepsTheSessionWhenKeysyIsUnavailable(t *testing.T) {
	f := newFakeKeysy(t)
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	f.unavailable = true
	expect(t, "logout", exitError, "", "you are still signed in")
	f.unavailable = false
	expect(t, "whoami", exitOK, "sam@acme.dev\n", "")
}

func TestExpiredAccessTokenIsRefreshed(t *testing.T) {
	f := newFakeKeysy(t)
	f.expiresIn = 1
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	for range 3 {
		expect(t, "whoami", exitOK, "sam@acme.dev\n", "")
	}
	if f.refreshes != 3 {
		t.Fatalf("refreshes = %d, want 3", f.refreshes)
	}
	f.active = nil
	expect(t, "whoami", exitNotSignedIn, "", "Run `keysy login` to sign in.")
	expect(t, "logout", exitOK, "Signed out\n", "")
}

func TestLogoutEndsTheSessionWithAnExpiredAccessToken(t *testing.T) {
	f := newFakeKeysy(t)
	f.expiresIn = 1
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	expect(t, "logout", exitOK, "Signed out\n", "")
	if len(f.active) != 0 {
		t.Fatalf("active sessions after logout = %v", f.active)
	}
}

func TestParallelCommandsRefreshOnce(t *testing.T) {
	f := newFakeKeysy(t)
	keyring.MockInitWithError(errors.New("the keyring mock is not safe for parallel use"))
	f.expiresIn = 1
	expect(t, "login", exitOK, "Signed in as sam@acme.dev\n", "")
	f.expiresIn = 3600
	var group sync.WaitGroup
	for range 20 {
		group.Go(func() {
			if code := run(newRootCommand(), []string{"whoami"}, io.Discard, io.Discard); code != exitOK {
				t.Errorf("whoami = %d", code)
			}
		})
	}
	group.Wait()
	if f.refreshes != 1 {
		t.Fatalf("refreshes = %d, want 1", f.refreshes)
	}
}

func TestInvalidOrigins(t *testing.T) {
	newFakeKeysy(t)
	for _, origin := range []string{"http://api.keysy.net", "https://api.keysy.net/v0", "https://user@api.keysy.net", "https://api.keysy.net?x=1", "api.keysy.net"} {
		t.Setenv("KEYSY_API_URL", origin)
		expect(t, "whoami", exitError, "", "KEYSY_API_URL: ")
	}
}

func TestMissingOrigin(t *testing.T) {
	for _, name := range []string{"KEYSY_API_URL", "KEYSY_AUTH_URL"} {
		t.Run(name, func(t *testing.T) {
			newFakeKeysy(t)
			t.Setenv(name, "")
			expect(t, "whoami", exitError, "", "set both KEYSY_API_URL and KEYSY_AUTH_URL, or neither")
		})
	}
}
