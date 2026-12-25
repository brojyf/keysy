package router

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newTestRouter(sessionCalls *int) *gin.Engine {
	gin.SetMode(gin.TestMode)
	session := func(c *gin.Context) {
		*sessionCalls++
		c.AbortWithStatus(http.StatusUnauthorized)
	}
	return New(Deps{Logger: slog.Default(), WebAppURL: "https://keysy.net", Session: session})
}

func TestNewRegistersEveryRoute(t *testing.T) {
	want := []string{
		"DELETE /v0/me",
		"DELETE /v0/me/sessions/:sessionId",
		"DELETE /v0/orgs/:orgId",
		"DELETE /v0/orgs/:orgId/invitations/:invitationId",
		"DELETE /v0/orgs/:orgId/members/:userId",
		"GET /health",
		"GET /v0/invitations/:invitationId",
		"GET /v0/me",
		"GET /v0/me/inbox",
		"GET /v0/me/sessions",
		"GET /v0/orgs",
		"GET /v0/orgs/:orgId/audit-log",
		"GET /v0/orgs/:orgId/invitations",
		"GET /v0/orgs/:orgId/members",
		"GET /v0/orgs/:orgId/secrets",
		"GET /v0/orgs/:orgId/secrets/value",
		"GET /v0/orgs/:orgId/secrets/values",
		"PATCH /v0/me",
		"PATCH /v0/orgs/:orgId",
		"PATCH /v0/orgs/:orgId/invitations/:invitationId",
		"PATCH /v0/orgs/:orgId/members/:userId",
		"PATCH /v0/orgs/:orgId/secrets",
		"POST /v0/invitations/:invitationId/accept",
		"POST /v0/me/cancel-deletion",
		"POST /v0/orgs",
		"POST /v0/orgs/:orgId/invitations",
		"POST /v0/orgs/:orgId/invitations/:invitationId/resend",
		"POST /v0/orgs/:orgId/leave",
		"POST /v0/orgs/:orgId/transfer-ownership",
	}
	var got []string
	for _, route := range newTestRouter(new(int)).Routes() {
		got = append(got, route.Method+" "+route.Path)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("routes = %v, want %v", got, want)
	}
}

func TestHealthSkipsSessionAndMiddleware(t *testing.T) {
	calls := 0
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	request.Header.Set("Origin", "https://evil.example")
	newTestRouter(&calls).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d because probes skip CORS", response.Code, http.StatusOK)
	}
	if calls != 0 {
		t.Fatalf("session calls = %d, want 0", calls)
	}
	if got := response.Header().Get("X-Request-Id"); got != "" {
		t.Fatalf("X-Request-Id = %q, want empty because probes skip middleware", got)
	}
}

func TestProtectedRoutesRunSession(t *testing.T) {
	router := newTestRouter(new(int))
	for _, route := range router.Routes() {
		if route.Method == http.MethodOptions || !strings.HasPrefix(route.Path, "/v0/") {
			continue
		}
		t.Run(route.Method+" "+route.Path, func(t *testing.T) {
			calls := 0
			response := httptest.NewRecorder()
			path := strings.NewReplacer(":orgId", "org", ":sessionId", "session").Replace(route.Path)
			newTestRouter(&calls).ServeHTTP(response, httptest.NewRequest(route.Method, path, nil))
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
			}
			if calls != 1 {
				t.Fatalf("session calls = %d, want 1", calls)
			}
		})
	}
}

func TestCLICallsOnlyAllowedRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := New(Deps{Logger: slog.Default(), WebAppURL: "https://keysy.net", Session: func(c *gin.Context) { c.Set("is_cli", true) }})
	var allowed []string
	for _, route := range router.Routes() {
		if !strings.HasPrefix(route.Path, "/v0/") {
			continue
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(route.Method, route.Path, nil))
		if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "CLI_FORBIDDEN") {
			allowed = append(allowed, route.Method+" "+route.Path)
		}
	}
	slices.Sort(allowed)
	if want := []string{"GET /v0/me", "GET /v0/orgs", "GET /v0/orgs/:orgId/secrets", "GET /v0/orgs/:orgId/secrets/values"}; !slices.Equal(allowed, want) {
		t.Fatalf("routes open to the CLI = %v, want %v", allowed, want)
	}
}

func TestPreflightSkipsSession(t *testing.T) {
	calls := 0
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodOptions, "/v0/orgs/org", nil)
	request.Header.Set("Origin", "https://keysy.net")
	request.Header.Set("Access-Control-Request-Method", http.MethodPatch)
	newTestRouter(&calls).ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNoContent)
	}
	if calls != 0 {
		t.Fatalf("session calls = %d, want 0", calls)
	}
}

func TestClientIPIgnoresForwardedHeaders(t *testing.T) {
	router := newTestRouter(new(int))
	var clientIP string
	router.GET("/client-ip", func(c *gin.Context) { clientIP = c.ClientIP() })
	request := httptest.NewRequest(http.MethodGet, "/client-ip", nil)
	request.RemoteAddr = "10.0.0.1:1234"
	request.Header.Set("X-Forwarded-For", "203.0.113.9")
	router.ServeHTTP(httptest.NewRecorder(), request)
	if clientIP != "10.0.0.1" {
		t.Fatalf("ClientIP = %q, want %q", clientIP, "10.0.0.1")
	}
}
