package login

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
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

func (f *loginFixture) cliLinks(t *testing.T) []*url.URL {
	t.Helper()
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://auth.keysy.test/v0/auth/cli?challenge="+cliChallenge()+"&port=51234", nil))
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
	matches := regexp.MustCompile(`<a [^>]*href="([^"]*)"`).FindAllStringSubmatch(w.Body.String(), -1)
	if len(matches) != 2 {
		t.Fatalf("links = %v, want Cancel and Authorize", matches)
	}
	var links []*url.URL
	for _, match := range matches {
		link, err := url.Parse(html.UnescapeString(match[1]))
		if err != nil {
			t.Fatal(err)
		}
		links = append(links, link)
	}
	return links
}

func (f *loginFixture) cliCode(t *testing.T) string {
	t.Helper()
	return f.cliLinks(t)[1].Query().Get("code")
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
	links := f.cliLinks(t)
	for _, link := range links {
		if link.Scheme != "http" || link.Host != "127.0.0.1:51234" || link.Path != "/callback" || link.Query().Get("state") != cliChallenge() {
			t.Errorf("link = %v", link)
		}
	}
	if cancel := links[0].Query(); cancel.Get("error") != "access_denied" || cancel.Has("code") {
		t.Errorf("Cancel sends %v", cancel)
	}
}

func TestGoogleErrorsStopTheCLI(t *testing.T) {
	f := newFixture(t)
	for googleError, cliError := range map[string]string{
		"access_denied":           "access_denied",
		"server_error":            "server_error",
		"temporarily_unavailable": "server_error",
	} {
		start := f.get("/v0/auth/cli?challenge=" + cliChallenge() + "&port=51234")
		location, err := url.Parse(start.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		w := f.callback(start.Result().Cookies()[0], url.Values{"state": {location.Query().Get("state")}, "error": {googleError}})
		want := "http://127.0.0.1:51234/callback?" + url.Values{"state": {cliChallenge()}, "error": {cliError}}.Encode()
		if w.Code != http.StatusFound || w.Header().Get("Location") != want {
			t.Errorf("%s = %d %q, want a redirect to %q", googleError, w.Code, w.Header().Get("Location"), want)
		}
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != cliOAuthCookieName || cookies[0].MaxAge >= 0 {
			t.Errorf("%s cleared cookies %v", googleError, cookies)
		}
	}
}

func (f *loginFixture) get(path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://auth.keysy.test"+path, nil))
	return w
}

func TestCLIDonePage(t *testing.T) {
	f := newFixture(t)
	for result, want := range map[string]struct {
		status int
		text   string
	}{
		"?result=signed-in": {200, "You&#39;re signed in"},
		"?result=canceled":  {200, "Sign-in canceled"},
		"?result=failed":    {200, "Sign-in failed"},
		"?result=consent":   {400, "INVALID_REQUEST"},
		"":                  {400, "INVALID_REQUEST"},
	} {
		if w := f.get("/v0/auth/cli/done" + result); w.Code != want.status || !strings.Contains(strings.ReplaceAll(w.Body.String(), "'", "&#39;"), want.text) {
			t.Errorf("done%s = %d %s", result, w.Code, w.Body)
		}
	}
}

func TestCLIPageLoadsItsAssets(t *testing.T) {
	f := newFixture(t)
	page := f.get("/v0/auth/cli/done?result=signed-in")
	if policy := page.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "default-src 'none'") || strings.Contains(policy, "unsafe") {
		t.Errorf("Content-Security-Policy = %q", policy)
	}
	assets := regexp.MustCompile(`(?:href|src)="(/[^"]*)"`).FindAllStringSubmatch(page.Body.String(), -1)
	if len(assets) == 0 {
		t.Fatal("the page has no assets")
	}
	for _, asset := range assets {
		w := f.get(asset[1])
		if w.Code != http.StatusOK {
			t.Errorf("%s = %d", asset[1], w.Code)
		}
		for _, linked := range regexp.MustCompile(`url\('\./([^']*)'\)`).FindAllStringSubmatch(w.Body.String(), -1) {
			if path := path.Join(path.Dir(asset[1]), linked[1]); f.get(path).Code != http.StatusOK {
				t.Errorf("%s = %d", path, f.get(path).Code)
			}
		}
	}
	if w := f.get("/v0/auth/cli/assets/"); w.Code != http.StatusNotFound {
		t.Errorf("asset list = %d, want 404", w.Code)
	}
}

func TestCLIPageUsesTheDesignTokens(t *testing.T) {
	design, err := os.ReadFile("../../../design/tokens/tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	served, err := os.ReadFile("assets/tokens.css")
	if err != nil || !bytes.Equal(design, served) {
		t.Errorf("assets/tokens.css is not design/tokens/tokens.css (%v). Run `go generate ./...` in auth.", err)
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
	if w := f.postCLI("token", map[string]string{"code": code, "codeVerifier": cliVerifier}); !strings.Contains(w.Body.String(), "CLI_CODE_EXPIRED") || !strings.Contains(w.Body.String(), "This sign-in has expired.") || f.googleCalls != 0 {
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
	for upstream, want := range map[int]int{400: 401, 401: 503, 429: 503, 500: 503} {
		f.refreshStatus = upstream
		if w := f.postCLI("refresh", refresh); w.Code != want {
			t.Errorf("refresh with Supabase %d = %d, want %d", upstream, w.Code, want)
		}
	}
	f.logoutToken = "keysy-access-2"
	for _, tc := range []struct{ refresh, logout, want, logoutCalls int }{
		{400, 204, 204, 0},
		{401, 204, 503, 0},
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
		"?port=51234", "?challenge=" + cliChallenge(), "?challenge=" + cliChallenge() + "&port=", "?challenge=" + cliChallenge() + "&port=0", "?challenge=" + cliChallenge() + "&port=65536",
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

type slowCLIBody struct {
	reader *strings.Reader
	waited bool
}

func (body *slowCLIBody) Read(p []byte) (int, error) {
	if !body.waited {
		body.waited = true
		time.Sleep(300 * time.Millisecond)
	}
	return body.reader.Read(p)
}

func TestCLISlowBodyGetsResponse(t *testing.T) {
	f := newFixture(t)
	server := httptest.NewUnstartedServer(f.router)
	server.Config.WriteTimeout = 200 * time.Millisecond
	server.Start()
	defer server.Close()
	body, _ := json.Marshal(map[string]string{"refreshToken": sealTestCookie(f.handler, cliRefreshName, "keysy-refresh")})
	request, err := http.NewRequest(http.MethodPost, server.URL+"/v0/auth/cli/refresh", &slowCLIBody{reader: strings.NewReader(string(body))})
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Expect", "100-continue")
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{ExpectContinueTimeout: time.Second}}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	io.Copy(io.Discard, response.Body)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("response = %d", response.StatusCode)
	}
}

func TestConcurrentBrowserSignIns(t *testing.T) {
	for _, order := range [][2]string{{"dashboard", "cli"}, {"cli", "dashboard"}} {
		t.Run(order[0], func(t *testing.T) {
			f := newFixture(t)
			paths := map[string]string{"dashboard": "/v0/auth/google", "cli": "/v0/auth/cli?challenge=" + cliChallenge() + "&port=51234"}
			names := map[string]string{"dashboard": oauthCookieName, "cli": cliOAuthCookieName}
			cookies := map[string]*http.Cookie{}
			states := map[string]string{}
			for _, flow := range order {
				w := f.get(paths[flow])
				location, err := url.Parse(w.Header().Get("Location"))
				if w.Code != http.StatusFound || err != nil || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].Name != names[flow] {
					t.Fatalf("start %s = %d, cookies %v", flow, w.Code, w.Result().Cookies())
				}
				cookies[flow] = w.Result().Cookies()[0]
				states[flow] = location.Query().Get("state")
			}
			for _, flow := range order {
				r := httptest.NewRequest(http.MethodGet, "/v0/auth/callback?"+url.Values{"code": {"google-code"}, "state": {states[flow]}}.Encode(), nil)
				for _, cookie := range cookies {
					r.AddCookie(cookie)
				}
				w := httptest.NewRecorder()
				f.router.ServeHTTP(w, r)
				want := http.StatusSeeOther
				if flow == "cli" {
					want = http.StatusOK
				}
				cleared := 0
				for _, cookie := range w.Result().Cookies() {
					if cookie.MaxAge < 0 {
						cleared++
						if cookie.Name != names[flow] {
							t.Errorf("cleared %s for %s", cookie.Name, flow)
						}
					}
				}
				if w.Code != want || cleared != 1 {
					t.Fatalf("callback %s = %d, cleared %d cookies", flow, w.Code, cleared)
				}
				delete(cookies, flow)
			}
		})
	}
}
