package router

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brojyf/keysy/api/internal/pgtest"
	"github.com/gin-gonic/gin"
)

// The whole CLI login: authorize in the browser, exchange the code, use the token, sign out.
func TestCLILoginPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const user = "10000000-0000-0000-0000-000000000001"
	if err := db.Exec("INSERT INTO auth.users (id, email) VALUES (?, 'sam@example.com')", user).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	engine := New(Deps{
		DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CLICodeKey: []byte("test key"),
		Session: func(c *gin.Context) {
			if _, err := c.Cookie("web"); err != nil {
				c.AbortWithStatus(http.StatusUnauthorized)
				return
			}
			c.Set("user_id", user)
		},
	})
	send := func(method, path, body, token string, web bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		if web {
			request.AddCookie(&http.Cookie{Name: "web", Value: "1"})
		}
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		return response
	}
	want := func(response *httptest.ResponseRecorder, status int, body string) {
		t.Helper()
		if response.Code != status || !strings.Contains(response.Body.String(), body) {
			t.Fatalf("status = %d, body = %s; want %d, %q", response.Code, response.Body.String(), status, body)
		}
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
	}

	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	authorizeBody := `{"codeChallenge":"` + base64.RawURLEncoding.EncodeToString(sum[:]) + `"}`
	want(send("POST", "/v0/cli/authorize", authorizeBody, "", false), 401, "")
	authorized := send("POST", "/v0/cli/authorize", authorizeBody, "", true)
	want(authorized, 201, `"expiresAt"`)
	var login struct{ Code string }
	if err := json.Unmarshal(authorized.Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	exchanged := send("POST", "/v0/cli/token", `{"codeVerifier":"`+verifier+`","code":"`+login.Code+`","deviceName":"laptop"}`, "", false)
	want(exchanged, 201, `"token":"keysy_cli_`)
	var result struct{ Token string }
	if err := json.Unmarshal(exchanged.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}

	want(send("GET", "/v0/me", "", result.Token, false), 200, `"email":"sam@example.com"`)
	want(send("GET", "/v0/orgs", "", result.Token, false), 200, "[]")
	want(send("GET", "/v0/me", "", result.Token+"x", false), 401, "UNAUTHENTICATED")
	// A web session does not help a request that sends a bad token.
	want(send("GET", "/v0/me", "", "wrong", true), 401, "UNAUTHENTICATED")

	// Every other route must reject the token, including routes added later.
	public := map[string]bool{"GET /health": true, "POST /v0/cli/token": true}
	for _, route := range engine.Routes() {
		name := route.Method + " " + route.Path
		if !cliRoutes[name] && !public[name] {
			want(send(route.Method, route.Path, "", result.Token, false), 403, "CLI_FORBIDDEN")
		}
	}

	want(send("DELETE", "/v0/cli/token", "", result.Token, false), 204, "")
	want(send("GET", "/v0/me", "", result.Token, false), 401, "UNAUTHENTICATED")

	// The session list shows CLI tokens. A user can revoke only their own, and revoking works at once.
	const other = "10000000-0000-0000-0000-000000000002"
	const token, otherToken, idleToken = "20000000-0000-0000-0000-000000000001", "20000000-0000-0000-0000-000000000002", "20000000-0000-0000-0000-000000000003"
	if err := db.Exec("INSERT INTO auth.users (id, email) VALUES (?, 'other@example.com')", other).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO public.cli_tokens (id, user_id, token_hash, device_name, last_used_at) VALUES
		(?, ?, sha256('keysy_cli_mine'), 'laptop', now()),
		(?, ?, sha256('keysy_cli_other'), 'other laptop', now()),
		(?, ?, sha256('keysy_cli_idle'), 'idle laptop', now() - interval '31 days')`,
		token, user, otherToken, other, idleToken, user).Error; err != nil {
		t.Fatal(err)
	}
	listed := send("GET", "/v0/me/sessions", "", "", true)
	want(listed, 200, `"id":"`+token+`","client":"cli","device":"laptop"`)
	if body := listed.Body.String(); strings.Contains(body, "other laptop") || strings.Contains(body, "idle laptop") {
		t.Fatalf("unexpected sessions: %s", body)
	}
	want(send("GET", "/v0/me", "", "keysy_cli_mine", false), 200, user)
	want(send("DELETE", "/v0/me/sessions/"+otherToken, "", "", true), 404, "SESSION_NOT_FOUND")
	want(send("DELETE", "/v0/me/sessions/"+token, "", "", true), 204, "")
	want(send("GET", "/v0/me", "", "keysy_cli_mine", false), 401, "UNAUTHENTICATED")
	want(send("GET", "/v0/me", "", "keysy_cli_other", false), 200, other)
}
