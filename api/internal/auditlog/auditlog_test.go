package auditlog

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

const testOrg = "20000000-0000-0000-0000-000000000001"

type fakeRoles struct {
	role string
	err  error
}

func (f fakeRoles) Role(context.Context, string, string) (string, error) { return f.role, f.err }
func request(h Handler, target, body string, ctx context.Context) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("user_id", "caller") })
	router.GET("/v0/orgs/:orgId/audit-log", h.List)
	r := httptest.NewRequest("GET", target, strings.NewReader(body))
	if ctx != nil {
		r = r.WithContext(ctx)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}
func TestHandlerValidation(t *testing.T) {
	base := "/v0/orgs/" + testOrg + "/audit-log"
	for _, tc := range []struct{ target, body, message string }{
		{"/v0/orgs/no/audit-log", "", "Use a valid organization ID."}, {base + "?bad=x", "", "Use only the actor, action, q, from, to, and after parameters."},
		{base + "?actor=%zz", "", "Use only the actor, action, q, from, to, and after parameters."},
		{base + "?q=x&q=y", "", "Give each parameter at most once."}, {base + "?q=", "", "Use a value for q."}, {base, "x", "Send no request body."},
		{base + "?actor=%FF", "", "Use 1 to 255 characters for actor."}, {base + "?q=%00", "", "Use 1 to 255 characters for q."}, {base + "?action=x", "", "Use a valid action."},
		{base + "?from=x", "", "Use an RFC 3339 time for from."}, {base + "?to=x", "", "Use an RFC 3339 time for to."},
		{base + "?from=2026-01-01T00:00:00Z&to=2026-01-01T00:00:00Z", "", "Use a from time before the to time."}, {base + "?after=x", "", "Use a cursor from a previous response."},
	} {
		t.Run(tc.message, func(t *testing.T) {
			w := request(Handler{Roles: fakeRoles{role: "developer"}}, tc.target, tc.body, nil)
			if w.Code != 400 || !strings.Contains(w.Body.String(), tc.message) || !strings.Contains(w.Body.String(), "INVALID_REQUEST") {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
}
func requireListener(t *testing.T) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("local TCP listener unavailable: %v", err)
	}
	listener.Close()
}

func TestAccessAndForward(t *testing.T) {
	requireListener(t)
	var calls atomic.Int32
	cursor := base64.RawURLEncoding.EncodeToString([]byte("2026-01-01T00:00:00Z|" + testOrg))
	want := url.Values{"actor": {"a@example.com"}, "q": {"x"}, "action": {"member_joined"}, "from": {"2026-01-01T00:00:00Z"}, "to": {"2026-01-02T00:00:00Z"}, "after": {cursor}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v0/orgs/"+testOrg+"/events" || !reflect.DeepEqual(r.URL.Query(), want) {
			t.Errorf("path=%s query=%v", r.URL.Path, r.URL.Query())
		}
		w.Write([]byte(`{"events":null,"total":0,"totalCapped":false,"nextCursor":null}`))
	}))
	defer server.Close()
	input := url.Values{"actor": {"a@example.com"}, "q": {"x"}, "action": {"member_joined"}, "from": {"2026-01-01T01:00:00+01:00"}, "to": {"2026-01-02T01:00:00+01:00"}, "after": {cursor}}
	target := "/v0/orgs/" + testOrg + "/audit-log?" + input.Encode()
	for _, tc := range []struct {
		role   string
		err    error
		status int
		code   string
		count  int32
	}{{"", nil, 404, "ORG_NOT_FOUND", 0}, {"", errors.New("db"), 500, "INTERNAL_ERROR", 0}, {"developer", nil, 200, `"events":[]`, 0}, {"owner", nil, 200, `"events":[]`, 1}, {"admin", nil, 200, `"events":[]`, 2}} {
		w := request(Handler{Roles: fakeRoles{tc.role, tc.err}, AuditURL: server.URL}, target, "", nil)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) || w.Header().Get("Cache-Control") != "no-store" || calls.Load() != tc.count {
			t.Fatalf("role=%s status=%d body=%s calls=%d", tc.role, w.Code, w.Body.String(), calls.Load())
		}
	}
}
func TestAuditFailureAndCancellation(t *testing.T) {
	requireListener(t)
	for _, tc := range []struct {
		name    string
		handler http.HandlerFunc
		timeout time.Duration
	}{
		{"status", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }, time.Second}, {"json", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("{")) }, time.Second},
		{"timeout", func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, 20 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := httptest.NewServer(tc.handler)
			defer s.Close()
			w := request(Handler{Roles: fakeRoles{role: "owner"}, AuditURL: s.URL, Timeout: tc.timeout}, "/v0/orgs/"+testOrg+"/audit-log", "", nil)
			if w.Code != 503 || !strings.Contains(w.Body.String(), "AUDIT_UNAVAILABLE") {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := request(Handler{Roles: fakeRoles{role: "owner"}}, "/v0/orgs/"+testOrg+"/audit-log", "", ctx)
	if w.Body.Len() != 0 {
		t.Fatalf("canceled request wrote %s", w.Body.String())
	}
}
func TestDetailsMapping(t *testing.T) {
	raw := map[string]json.RawMessage{"role": json.RawMessage(`"developer"`), "member_email": json.RawMessage(`"member"`), "invited_by_email": json.RawMessage(`"inviter"`), "account_deleted": json.RawMessage(`false`), "secret": json.RawMessage(`"hidden"`),
		"added": json.RawMessage(`["A"]`), "changed": json.RawMessage(`["B"]`), "renamed": json.RawMessage(`[{"from":"C","to":"D"}]`), "deleted": json.RawMessage(`["E"]`), "folder": json.RawMessage(`"app"`)}
	for _, tc := range []struct {
		action string
		want   string
	}{{"member_joined", `{"role":"developer"}`}, {"member_left", `{"accountDeleted":false,"role":"developer"}`}, {"member_removed", `{"role":"developer"}`}, {"member_role_changed", `{"role":"developer"}`}, {"owner_transferred", `{}`},
		{"secrets_updated", `{"added":["A"],"changed":["B"],"deleted":["E"],"renamed":[{"from":"C","to":"D"}]}`}, {"unknown", `{}`}} {
		b, _ := json.Marshal(mapDetails(tc.action, raw))
		if string(b) != tc.want {
			t.Errorf("%s: %s", tc.action, b)
		}
	}
	if len(mapDetails("member_left", nil)) != 0 {
		t.Fatal("missing fields were added")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestInMemoryAuditClient(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("X-Internal-Key") != "test-key" {
			t.Error("missing internal key")
		}
		if r.URL.Path != "/v0/orgs/"+testOrg+"/events" || r.URL.Query().Get("from") != "2026-01-01T00:00:00Z" {
			t.Errorf("unexpected request: %s", r.URL.String())
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"events":[{"id":"id","occurredAt":"time","action":"member_removed","actorEmail":"actor","target":"member","details":{"role":"developer","secret":"hidden"}},{"id":"id2","occurredAt":"time","action":"member_left","actorEmail":"actor","target":null,"details":{}}],"total":2,"totalCapped":false,"nextCursor":null}`)), Header: make(http.Header)}, nil
	})}
	target := "/v0/orgs/" + testOrg + "/audit-log?from=" + url.QueryEscape("2026-01-01T01:00:00+01:00")
	for _, role := range []string{"developer", "owner", "admin"} {
		w := request(Handler{Roles: fakeRoles{role: role}, AuditURL: "http://audit", AuditKey: "test-key", Client: client}, target, "", nil)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s", role, w.Code, w.Body.String())
		}
		if role == "developer" && (calls != 0 || !strings.Contains(w.Body.String(), `"events":[]`)) {
			t.Fatal(w.Body.String())
		}
		if role != "developer" && (!strings.Contains(w.Body.String(), `"target":"member","details":{"role":"developer"}`) || !strings.Contains(w.Body.String(), `"target":null,"details":{}`) || strings.Contains(w.Body.String(), "secret")) {
			t.Fatal(w.Body.String())
		}
	}
	if calls != 2 {
		t.Fatalf("calls=%d", calls)
	}
	for _, transport := range []roundTripFunc{
		func(*http.Request) (*http.Response, error) { return nil, errors.New("transport") },
		func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		},
		func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{")), Header: make(http.Header)}, nil
		},
		func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() },
	} {
		w := request(Handler{Roles: fakeRoles{role: "owner"}, AuditURL: "http://audit", Client: &http.Client{Transport: transport}, Timeout: time.Millisecond}, target, "", nil)
		if w.Code != 503 || !strings.Contains(w.Body.String(), "AUDIT_UNAVAILABLE") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := request(Handler{Roles: fakeRoles{role: "owner"}}, target, "", ctx)
	if w.Body.Len() != 0 {
		t.Fatal(w.Body.String())
	}
}

func TestCanceledDuringAuditRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var logs bytes.Buffer
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		cancel()
		<-r.Context().Done()
		return nil, r.Context().Err()
	})}
	w := request(Handler{Roles: fakeRoles{role: "owner"}, AuditURL: "http://audit", Client: client, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}, "/v0/orgs/"+testOrg+"/audit-log", "", ctx)
	if w.Body.Len() != 0 || logs.Len() != 0 {
		t.Fatalf("canceled request wrote body=%s log=%s", w.Body.String(), logs.String())
	}
}

func TestErrorLogging(t *testing.T) {
	const email = "private@example.com"
	const key = "internal-secret"
	target := "/v0/orgs/" + testOrg + "/audit-log?actor=" + url.QueryEscape(email)
	for _, tc := range []struct {
		name, message, cause string
		roles                fakeRoles
		transport            roundTripFunc
		status               int
	}{
		{"role", "audit role lookup failed", "database unavailable", fakeRoles{err: errors.New("database unavailable")}, nil, 500},
		{"transport", "audit service request failed", "transport unavailable", fakeRoles{role: "owner"}, func(*http.Request) (*http.Response, error) { return nil, errors.New("transport unavailable") }, 503},
		{"status", "audit service request failed", "audit returned status 401", fakeRoles{role: "owner"}, func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
		}, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			h := Handler{Roles: tc.roles, AuditURL: "http://audit", AuditKey: key, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
			if tc.transport != nil {
				h.Client = &http.Client{Transport: tc.transport}
			}
			w := request(h, target, "", nil)
			var entry map[string]any
			if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
				t.Fatalf("log=%q: %v", logs.String(), err)
			}
			if w.Code != tc.status || entry["level"] != "ERROR" || entry["msg"] != tc.message || entry["error"] != tc.cause {
				t.Fatalf("status=%d log=%s", w.Code, logs.String())
			}
			if strings.Contains(logs.String(), email) || strings.Contains(logs.String(), key) || strings.Contains(logs.String(), url.QueryEscape(email)) {
				t.Fatalf("private value in log: %s", logs.String())
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var logs bytes.Buffer
	w := request(Handler{Roles: fakeRoles{err: errors.New("failed")}, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}, target, "", ctx)
	if w.Body.Len() != 0 || logs.Len() != 0 {
		t.Fatalf("body=%s log=%s", w.Body.String(), logs.String())
	}
}

// The default client forwards custom headers on a redirect, so a redirect would leak the internal key.
func TestAuditRedirectIsNotFollowed(t *testing.T) {
	requireListener(t)
	var leaked atomic.Value
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Store(r.Header.Get("X-Internal-Key"))
		w.Write([]byte(`{"events":[],"total":0,"totalCapped":false,"nextCursor":null}`))
	}))
	defer other.Close()
	// localhost is a different host from the 127.0.0.1 that the first server uses.
	target := strings.Replace(other.URL, "127.0.0.1", "localhost", 1)
	audit := httptest.NewServer(http.RedirectHandler(target, http.StatusTemporaryRedirect))
	defer audit.Close()
	w := request(Handler{Roles: fakeRoles{role: "owner"}, AuditURL: audit.URL, AuditKey: "internal-secret"}, "/v0/orgs/"+testOrg+"/audit-log", "", nil)
	if key := leaked.Load(); key != nil {
		t.Fatalf("redirect target received the request with key %q", key)
	}
	if w.Code != 503 || !strings.Contains(w.Body.String(), "AUDIT_UNAVAILABLE") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
