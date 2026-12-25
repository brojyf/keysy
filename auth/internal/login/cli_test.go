package login

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const cliVerifier = "a-cli-verifier-that-never-leaves-the-terminal"

func cliChallenge() string {
	hash := sha256.Sum256([]byte(cliVerifier))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func (f *loginFixture) postCLI(path string, body map[string]string) *httptest.ResponseRecorder {
	content, _ := json.Marshal(body)
	r := httptest.NewRequest(http.MethodPost, "https://auth.keysy.test/v0/auth/cli/"+path, strings.NewReader(string(content)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "keysy-cli/test (darwin)")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, r)
	return w
}

func (f *loginFixture) cliConsentPage(t *testing.T, query string) string {
	t.Helper()
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://auth.keysy.test/v0/auth/cli?challenge="+cliChallenge()+query, nil))
	location, err := url.Parse(w.Header().Get("Location"))
	if w.Code != http.StatusFound || err != nil || location.Query().Get("prompt") != "select_account" {
		t.Fatalf("start = %d, location %v", w.Code, location)
	}
	w = f.callback(w.Result().Cookies()[0], url.Values{"state": {location.Query().Get("state")}, "code": {"google-code"}})
	if w.Code != http.StatusOK || f.googleCalls != 0 || f.supabaseCalls != 0 {
		t.Fatalf("callback = %d, Google calls %d, Supabase calls %d", w.Code, f.googleCalls, f.supabaseCalls)
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.MaxAge >= 0 {
			t.Errorf("a CLI sign-in set the cookie %s", cookie.Name)
		}
	}
	if strings.Contains(w.Body.String(), "google-code") || w.Header().Get("Cache-Control") != "no-store" {
		t.Error("the page shows the Google code or can be cached")
	}
	return w.Body.String()
}

func (f *loginFixture) cliCode(t *testing.T) string {
	t.Helper()
	match := regexp.MustCompile(`<textarea[^>]*>([^<]*)</textarea>`).FindStringSubmatch(f.cliConsentPage(t, ""))
	if match == nil {
		t.Fatal("the page has no code to paste")
	}
	return html.UnescapeString(match[1])
}

func decodeCLISession(t *testing.T, w *httptest.ResponseRecorder) (access, refresh string) {
	t.Helper()
	var body struct {
		AccessToken, RefreshToken string
		ExpiresIn                 int
	}
	if json.Unmarshal(w.Body.Bytes(), &body) != nil || w.Code != http.StatusOK || body.ExpiresIn <= 0 {
		t.Fatalf("session = %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "keysy-access") || strings.Contains(w.Body.String(), "keysy-refresh") {
		t.Error("the response has an unsealed Supabase token")
	}
	return body.AccessToken, body.RefreshToken
}

func TestCLISession(t *testing.T) {
	f := newFixture(t)
	_, refresh := decodeCLISession(t, f.postCLI("token", map[string]string{"code": f.cliCode(t), "codeVerifier": cliVerifier}))
	if f.googleForm.Get("code") != "google-code" || f.googleForm.Get("code_verifier") == "" || f.supabaseAgent != "keysy-cli/test (darwin)" {
		t.Errorf("Google form %v, Supabase agent %q", f.googleForm, f.supabaseAgent)
	}
	_, refresh = decodeCLISession(t, f.postCLI("refresh", map[string]string{"refreshToken": refresh}))
	if f.refreshGrant["refresh_token"] != "keysy-refresh" {
		t.Errorf("refresh grant = %v", f.refreshGrant)
	}
	f.logoutToken = "keysy-access-2"
	if w := f.postCLI("logout", map[string]string{"refreshToken": refresh}); w.Code != http.StatusNoContent || f.logoutCalls != 1 || f.refreshGrant["refresh_token"] != "keysy-refresh-2" {
		t.Errorf("logout = %d, calls %d", w.Code, f.logoutCalls)
	}
}

func TestCLICallbackLinksGoOnlyToThisDevice(t *testing.T) {
	f := newFixture(t)
	page := f.cliConsentPage(t, "&port=51234")
	links := regexp.MustCompile(`href="([^"]*)"`).FindAllStringSubmatch(page, -1)
	if len(links) != 2 || strings.Contains(page, "<textarea") {
		t.Fatalf("links = %v, want Authorize and Cancel and no code to paste", links)
	}
	var queries []url.Values
	for _, link := range links {
		target, err := url.Parse(html.UnescapeString(link[1]))
		if err != nil || target.Scheme != "http" || target.Host != "127.0.0.1:51234" || target.Path != "/callback" || target.Query().Get("state") != cliChallenge() {
			t.Fatalf("link = %v, %v", target, err)
		}
		queries = append(queries, target.Query())
	}
	if queries[1].Get("error") != "access_denied" || queries[1].Has("code") {
		t.Errorf("Cancel sends %v", queries[1])
	}
	decodeCLISession(t, f.postCLI("token", map[string]string{"code": queries[0].Get("code"), "codeVerifier": cliVerifier}))
}

func TestCLIDonePage(t *testing.T) {
	f := newFixture(t)
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://auth.keysy.test/v0/auth/cli/done", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Return to your terminal") {
		t.Errorf("done = %d %s", w.Code, w.Body)
	}
}

func TestWrongCLICodeDoesNotUseUpTheGoogleCode(t *testing.T) {
	f := newFixture(t)
	code := f.cliCode(t)
	for name, body := range map[string]map[string]string{
		"other verifier": {"code": code, "codeVerifier": "attacker"},
		"cut code":       {"code": code[:len(code)-1], "codeVerifier": cliVerifier},
		"cookie as code": {"code": sealTestCookie(f.handler, refreshCookieName, "x"), "codeVerifier": cliVerifier},
	} {
		if w := f.postCLI("token", body); w.Code != 400 || !strings.Contains(w.Body.String(), "CLI_CODE_WRONG") || f.googleCalls != 0 {
			t.Errorf("%s = %d %s, Google calls %d", name, w.Code, w.Body, f.googleCalls)
		}
	}
	f.handler.now = func() time.Time { return time.Now().Add(transactionLifetime) }
	if w := f.postCLI("token", map[string]string{"code": code, "codeVerifier": cliVerifier}); !strings.Contains(w.Body.String(), "CLI_CODE_EXPIRED") || f.googleCalls != 0 {
		t.Errorf("expired code = %d %s", w.Code, w.Body)
	}
}

func TestBrowserAndCLITokensAreNotInterchangeable(t *testing.T) {
	f := newFixture(t)
	browser := sealTestCookie(f.handler, refreshCookieName, "keysy-refresh")
	if w := f.postCLI("refresh", map[string]string{"refreshToken": browser}); w.Code != http.StatusUnauthorized {
		t.Errorf("browser refresh token = %d", w.Code)
	}
	if w := f.postCLI("logout", map[string]string{"refreshToken": browser}); w.Code != http.StatusUnauthorized {
		t.Errorf("logout with a browser refresh token = %d", w.Code)
	}
	if f.refreshCalls != 0 || f.logoutCalls != 0 {
		t.Error("a browser token reached Supabase")
	}
}

func TestCLIUpstreamFailures(t *testing.T) {
	f := newFixture(t)
	refresh := map[string]string{"refreshToken": sealTestCookie(f.handler, cliRefreshName, "keysy-refresh")}
	for upstream, want := range map[int]int{400: 401, 429: 503, 500: 503} {
		f.refreshStatus = upstream
		if w := f.postCLI("refresh", refresh); w.Code != want {
			t.Errorf("refresh with Supabase %d = %d, want %d", upstream, w.Code, want)
		}
	}
	f.logoutToken = "keysy-access-2"
	for _, tc := range []struct{ refresh, logout, want, logoutCalls int }{
		{400, 204, 204, 0},
		{500, 204, 503, 0},
		{200, 401, 503, 1},
		{200, 403, 503, 1},
		{200, 500, 503, 1},
		{200, 204, 204, 1},
	} {
		f.refreshStatus, f.logoutStatus, f.logoutCalls = tc.refresh, tc.logout, 0
		if w := f.postCLI("logout", refresh); w.Code != tc.want || f.logoutCalls != tc.logoutCalls {
			t.Errorf("logout with Supabase refresh %d and logout %d = %d after %d calls, want %d after %d", tc.refresh, tc.logout, w.Code, f.logoutCalls, tc.want, tc.logoutCalls)
		}
	}
}

func TestCLIRejectsInvalidRequests(t *testing.T) {
	f := newFixture(t)
	for _, query := range []string{"", "?challenge=short", "?challenge=" + cliChallenge() + "&next=x", "?challenge=" + cliChallenge() + "&challenge=" + cliChallenge(),
		"?port=51234", "?challenge=" + cliChallenge() + "&port=", "?challenge=" + cliChallenge() + "&port=0", "?challenge=" + cliChallenge() + "&port=65536",
		"?challenge=" + cliChallenge() + "&port=80@evil.test", "?challenge=" + cliChallenge() + "&port=51234&port=51235"} {
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://auth.keysy.test/v0/auth/cli"+query, nil))
		if w.Code != http.StatusBadRequest {
			t.Errorf("start%s = %d", query, w.Code)
		}
	}
	if w := f.postCLI("token", map[string]string{"code": strings.Repeat("a", maxCLIBody)}); w.Code != http.StatusBadRequest {
		t.Errorf("large body = %d", w.Code)
	}
	if w := f.postCLI("refresh", map[string]string{"unknown": "x"}); w.Code != http.StatusBadRequest {
		t.Errorf("unknown field = %d", w.Code)
	}
}
