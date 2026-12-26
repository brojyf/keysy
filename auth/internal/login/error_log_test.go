package login

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestUpstreamFailuresLogTheirCause(t *testing.T) {
	const google, supabase, signOut = "google code exchange failed", "supabase session request failed", "supabase sign-out failed"
	callback := func(t *testing.T, f *loginFixture) *httptest.ResponseRecorder {
		cookie, authorization := f.start(t)
		return f.callback(cookie, url.Values{"code": {"google-code"}, "state": {authorization.Get("state")}})
	}
	googleError := func(code string, cli bool) func(*testing.T, *loginFixture) *httptest.ResponseRecorder {
		return func(t *testing.T, f *loginFixture) *httptest.ResponseRecorder {
			cookie, authorization := f.start(t)
			if cli {
				start := f.get("/v0/auth/cli?challenge=" + cliChallenge() + "&port=51234")
				location, err := url.Parse(start.Header().Get("Location"))
				if err != nil {
					t.Fatal(err)
				}
				cookie, authorization = start.Result().Cookies()[0], location.Query()
			}
			return f.callback(cookie, url.Values{"error": {code}, "error_description": {"secret-provider-details"}, "state": {authorization.Get("state")}})
		}
	}
	refresh := func(_ *testing.T, f *loginFixture) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, refreshRequest(f, "https://app.keysy.test", "keysy-refresh"))
		return w
	}
	logout := func(cookieName, token string) func(*testing.T, *loginFixture) *httptest.ResponseRecorder {
		return func(_ *testing.T, f *loginFixture) *httptest.ResponseRecorder {
			r := httptest.NewRequest(http.MethodPost, "/v0/auth/logout", nil)
			r.Header.Set("Origin", "https://app.keysy.test")
			r.AddCookie(&http.Cookie{Name: cookieName, Value: sealTestCookie(f.handler, cookieName, token)})
			w := httptest.NewRecorder()
			f.router.ServeHTTP(w, r)
			return w
		}
	}
	oversized := `{"access_token":"` + strings.Repeat("x", 4096) + `","refresh_token":"keysy-refresh","token_type":"bearer","expires_in":3600}`
	for _, test := range []struct {
		name  string
		setup func(*loginFixture)
		send  func(*testing.T, *loginFixture) *httptest.ResponseRecorder
		code  int
		want  []string
	}{
		{"google returns an error", func(*loginFixture) {}, googleError("server_error", false), 400, []string{"google sign-in failed", `"code":"server_error"`}},
		{"google returns free-form text", func(*loginFixture) {}, googleError("person@example.com", false), 400, []string{"google sign-in failed", `"code":"invalid"`}},
		{"google returns an error to the CLI", func(*loginFixture) {}, googleError("server_error", true), 302, []string{"google sign-in failed", `"code":"server_error"`}},
		{"google rejects the code", func(f *loginFixture) {
			f.googleStatus, f.googleBody = 400, `{"error":"invalid_grant","error_description":"secret-provider-details"}`
		}, callback, 400, []string{google, `"status":400`, `"code":"invalid_grant"`}},
		{"google network error", func(f *loginFixture) { f.handler.oauth.Endpoint.TokenURL = "http://127.0.0.1:1" }, callback, 503, []string{google, "connection refused"}},
		{"google sends invalid JSON", func(f *loginFixture) { f.googleBody = "google-access" }, callback, 503, []string{google, "cannot parse json"}},
		{"google unavailable", func(f *loginFixture) { f.googleStatus = 503 }, callback, 503, []string{google, `"status":503`}},
		{"google sends no ID token", func(f *loginFixture) { f.googleBody = `{"access_token":"google-access","token_type":"Bearer"}` }, callback, 502, []string{google, `"reason":"missing_id_token"`}},
		{"supabase rejects the ID token", func(f *loginFixture) { f.supabaseStatus = 400 }, callback, 400, []string{supabase, `"grant_type":"id_token"`, `"status":400`}},
		{"supabase rejects the key on refresh", func(f *loginFixture) { f.refreshStatus = 401 }, refresh, 503, []string{supabase, `"grant_type":"refresh_token"`, `"status":401`}},
		{"supabase unavailable", func(f *loginFixture) { f.supabaseStatus = 503 }, callback, 503, []string{supabase, `"grant_type":"id_token"`, `"status":503`}},
		{"supabase sends invalid JSON", func(f *loginFixture) { f.supabaseBody = `keysy-access` }, callback, 502, []string{supabase, `"reason":"invalid_json"`}},
		{"supabase sends no refresh token", func(f *loginFixture) { f.supabaseBody = `{"access_token":"keysy-access"}` }, callback, 502, []string{supabase, `"reason":"missing_fields"`}},
		{"supabase sends too much", func(f *loginFixture) { f.supabaseBody = strings.Repeat(" ", 1<<20+1) }, callback, 502, []string{supabase, `"reason":"response_too_large"`}},
		{"session cookie too large", func(f *loginFixture) { f.supabaseBody = oversized }, callback, 502, []string{"session cookie rejected", accessCookieName}},
		{"refresh unavailable", func(f *loginFixture) { f.refreshStatus = 429 }, refresh, 503, []string{supabase, `"grant_type":"refresh_token"`, `"status":429`}},
		{"refresh network error", func(f *loginFixture) { f.handler.supabaseURL = "http://127.0.0.1:1" }, refresh, 503, []string{supabase, `"grant_type":"refresh_token"`, "connection refused"}},
		{"sign-out unavailable", func(f *loginFixture) { f.logoutStatus = 503 }, logout(accessCookieName, "keysy-access"), 503, []string{signOut, `"status":503`}},
		{"sign-out network error", func(f *loginFixture) { f.handler.supabaseURL = "http://127.0.0.1:1" }, logout(accessCookieName, "keysy-access"), 503, []string{signOut, "connection refused"}},
		{"sign-out after refresh", func(f *loginFixture) { f.logoutStatus, f.logoutToken = 401, "keysy-access-2" }, logout(refreshCookieName, "keysy-refresh"), 503, []string{signOut, `"status":401`}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			f := newFixture(t)
			test.setup(f)
			if w := test.send(t, f); w.Code != test.code {
				t.Fatalf("status = %d, want %d: %s", w.Code, test.code, w.Body)
			}
			if strings.Count(logs.String(), `"level":"ERROR"`) != 1 {
				t.Fatalf("want one error log: %s", logs.String())
			}
			for _, want := range test.want {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("logs miss %s: %s", want, logs.String())
				}
			}
			for _, secret := range []string{"google-secret", "google-code", "google-id", "google-access", "keysy-access", "keysy-refresh", "secret-provider-details", "person@example.com", "grant_type=", "http://"} {
				if strings.Contains(strings.ReplaceAll(logs.String(), accessCookieName, ""), secret) {
					t.Errorf("logs contain %s: %s", secret, logs.String())
				}
			}
		})
	}
}

func TestExpiredSessionLogsNoError(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	f := newFixture(t)
	f.refreshStatus = 400
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, refreshRequest(f, "https://app.keysy.test", "keysy-refresh"))
	if w.Code != http.StatusUnauthorized || logs.Len() != 0 {
		t.Fatalf("status = %d, logs = %s", w.Code, logs.String())
	}
}

type cancelingTransport struct{ cancel context.CancelFunc }

func (transport cancelingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: cancelingBody{transport.cancel}, Header: make(http.Header)}, nil
}

type cancelingBody struct{ cancel context.CancelFunc }

func (body cancelingBody) Read([]byte) (int, error) { body.cancel(); return 0, context.Canceled }
func (body cancelingBody) Close() error             { return nil }

func TestCanceledResponseBodyLogsNoError(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.handler.httpClient = &http.Client{Transport: cancelingTransport{cancel}}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, refreshRequest(f, "https://app.keysy.test", "keysy-refresh").WithContext(ctx))
	if w.Code != http.StatusBadGateway || logs.Len() != 0 {
		t.Fatalf("status = %d, logs = %s", w.Code, logs.String())
	}
}
