package events

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brojyf/keysy/audit/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestErrorLogging(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const email = "private@example.com"
	const key = "configured-secret"
	const wrongKey = "sent-secret"
	base := "/v0/orgs/" + uuid.NewString() + "/events?actor=" + email
	for _, tc := range []struct {
		name, configured, sent, path, level, message, attribute, value string
		status                                                         int
		err                                                            error
	}{
		{"missing key", key, "", base, "WARN", "audit events unauthorized", "reason", "invalid internal key", 401, nil},
		{"wrong key", key, wrongKey, base, "WARN", "audit events unauthorized", "reason", "invalid internal key", 401, nil},
		{"empty configured key", "", wrongKey, base, "WARN", "audit events unauthorized", "reason", "invalid internal key", 401, nil},
		{"validation", key, key, base + "&action=invalid", "WARN", "audit events validation failed", "reason", "Use a valid action.", 400, nil},
		{"query", key, key, base, "ERROR", "audit events query failed", "error", "database unavailable", 500, errors.New("database unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			r := gin.New()
			r.GET("/v0/orgs/:orgId/events", (Handler{Store: &fakeStore{err: tc.err}, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Key: tc.configured}).Get)
			req := httptest.NewRequest("GET", tc.path, nil)
			req.Header.Set("X-Internal-Key", tc.sent)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			var entry map[string]any
			if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
				t.Fatalf("log=%q: %v", logs.String(), err)
			}
			if w.Code != tc.status || entry["level"] != tc.level || entry["msg"] != tc.message || entry[tc.attribute] != tc.value {
				t.Fatalf("status=%d log=%s", w.Code, logs.String())
			}
			if tc.status != 500 && entry["status"] != float64(tc.status) {
				t.Fatalf("missing status: %s", logs.String())
			}
			for _, secret := range []string{email, key, wrongKey} {
				if strings.Contains(logs.String(), secret) {
					t.Fatalf("private value in log: %s", logs.String())
				}
			}
		})
	}
}

type fakeStore struct {
	page   store.EventPage
	err    error
	called bool
	cancel context.CancelFunc
	filter store.Filters
}

func (s *fakeStore) ListEvents(ctx context.Context, f store.Filters) (store.EventPage, error) {
	s.called = true
	s.filter = f
	if s.cancel != nil {
		s.cancel()
	}
	return s.page, s.err
}
func router(s *fakeStore) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Request.Header.Set("X-Internal-Key", "test-key") })
	r.GET("/v0/orgs/:orgId/events", (Handler{Store: s, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Key: "test-key"}).Get)
	return r
}
func TestValidation(t *testing.T) {
	base := "/v0/orgs/" + uuid.NewString() + "/events"
	cases := []struct{ name, path, body, message string }{
		{"org", "/v0/orgs/invalid/events", "", "Use a valid organization ID."},
		{"unknown", base + "?x=1", "", "Use only the actor, action, q, from, to, and after parameters."},
		{"malformed", base + "?actor=%zz", "", "Use only the actor, action, q, from, to, and after parameters."},
		{"duplicate", base + "?actor=a&actor=b", "", "Give each parameter at most once."},
		{"body", base, "x", "Send no request body."},
		{"actor long", base + "?actor=" + strings.Repeat("界", 256), "", "Use 1 to 255 characters for actor."},
		{"actor control", base + "?actor=%0A", "", "Use 1 to 255 characters for actor."},
		{"actor utf8", base + "?actor=%FF", "", "Use 1 to 255 characters for actor."},
		{"q long", base + "?q=" + strings.Repeat("界", 513), "", "Use 1 to 512 characters for q."},
		{"q control", base + "?q=%7F", "", "Use 1 to 512 characters for q."},
		{"q utf8", base + "?q=%FF", "", "Use 1 to 512 characters for q."},
		{"action", base + "?action=no", "", "Use a valid action."},
		{"from", base + "?from=2026-01-01", "", "Use an RFC 3339 time for from."},
		{"to", base + "?to=2026-01-01", "", "Use an RFC 3339 time for to."},
		{"range", base + "?from=2026-01-01T00:00:00Z&to=2026-01-01T00:00:00Z", "", "Use a from time before the to time."},
		{"after", base + "?after=bad", "", "Use a cursor from a previous response."},
	}
	for _, name := range []string{"actor", "action", "q", "from", "to", "after"} {
		cases = append(cases, struct{ name, path, body, message string }{"empty " + name, base + "?" + name + "=", "", "Use a value for " + name + "."})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &fakeStore{}
			req := httptest.NewRequest("GET", tc.path, strings.NewReader(tc.body))
			w := httptest.NewRecorder()
			router(s).ServeHTTP(w, req)
			var result struct {
				Error struct{ Code, Message string }
			}
			err := json.Unmarshal(w.Body.Bytes(), &result)
			if err != nil || w.Code != 400 || result.Error.Code != "INVALID_REQUEST" || result.Error.Message != tc.message || s.called {
				t.Fatalf("status=%d body=%s called=%v err=%v", w.Code, w.Body.String(), s.called, err)
			}
		})
	}
	t.Run("transfer encoding", func(t *testing.T) {
		s := &fakeStore{}
		req := httptest.NewRequest("GET", base, nil)
		req.TransferEncoding = []string{"chunked"}
		w := httptest.NewRecorder()
		router(s).ServeHTTP(w, req)
		if !strings.Contains(w.Body.String(), "Send no request body.") {
			t.Fatal(w.Body.String())
		}
	})
	t.Run("255 characters", func(t *testing.T) {
		s := &fakeStore{}
		w := httptest.NewRecorder()
		router(s).ServeHTTP(w, httptest.NewRequest("GET", base+"?actor="+strings.Repeat("界", 255)+"&q="+strings.Repeat("a", 255), nil))
		if w.Code != 200 || !s.called {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	})
	t.Run("q 512 characters", func(t *testing.T) {
		s := &fakeStore{}
		w := httptest.NewRecorder()
		router(s).ServeHTTP(w, httptest.NewRequest("GET", base+"?q="+strings.Repeat("界", 512), nil))
		if w.Code != 200 || !s.called {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	})
}
func TestCursor(t *testing.T) {
	c := store.Cursor{OccurredAt: time.Date(2026, 1, 1, 2, 3, 4, 123, time.FixedZone("offset", 3600)), EventID: uuid.New()}
	got, ok := decodeCursor(encodeCursor(c))
	if !ok || !got.OccurredAt.Equal(c.OccurredAt) || got.OccurredAt.Location() != time.UTC || got.EventID != c.EventID {
		t.Fatalf("cursor=%+v ok=%v", got, ok)
	}
	for _, raw := range []string{"!", base64.RawURLEncoding.EncodeToString([]byte("x")), base64.RawURLEncoding.EncodeToString([]byte("x|y")), base64.RawURLEncoding.EncodeToString([]byte("2026-01-01T00:00:00Z|bad")), base64.RawURLEncoding.EncodeToString([]byte("2026-01-01T00:00:00Z|" + uuid.NewString() + "|x"))} {
		if _, ok := decodeCursor(raw); ok {
			t.Fatalf("accepted %q", raw)
		}
	}
}
func TestHandler(t *testing.T) {
	base := "/v0/orgs/" + uuid.NewString() + "/events"
	s := &fakeStore{}
	w := httptest.NewRecorder()
	router(s).ServeHTTP(w, httptest.NewRequest("GET", base, nil))
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Body.String() != `{"events":[],"nextCursor":null,"total":0,"totalCapped":false}` {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	e := store.AuditEvent{EventID: uuid.New(), OccurredAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Action: "member_joined", ActorEmail: "a@example.com", Details: json.RawMessage(`{"role":"developer"}`)}
	s = &fakeStore{page: store.EventPage{Events: []store.AuditEvent{e}, Total: 1}}
	w = httptest.NewRecorder()
	router(s).ServeHTTP(w, httptest.NewRequest("GET", base, nil))
	var result struct {
		Events []store.AuditEvent `json:"events"`
		Next   *string            `json:"nextCursor"`
		Total  int                `json:"total"`
	}
	err := json.Unmarshal(w.Body.Bytes(), &result)
	if err != nil || w.Code != 200 || len(result.Events) != 1 || result.Events[0].EventID != e.EventID || string(result.Events[0].Details) != string(e.Details) || result.Next != nil || result.Total != 1 {
		t.Fatalf("body=%s err=%v", w.Body.String(), err)
	}
	s = &fakeStore{err: errors.New("private email")}
	w = httptest.NewRecorder()
	router(s).ServeHTTP(w, httptest.NewRequest("GET", base, nil))
	if w.Code != 500 || w.Body.String() != `{"error":{"code":"INTERNAL_ERROR","message":"The audit events could not be loaded."}}` {
		t.Fatalf("body=%s", w.Body.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	s = &fakeStore{cancel: cancel, err: context.Canceled}
	w = httptest.NewRecorder()
	router(s).ServeHTTP(w, httptest.NewRequest("GET", base, nil).WithContext(ctx))
	if w.Body.Len() != 0 {
		t.Fatalf("canceled body=%s", w.Body.String())
	}
}

func TestHandlerReturnsTarget(t *testing.T) {
	base := "/v0/orgs/" + uuid.NewString() + "/events"
	target := "bob@example.com"
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &fakeStore{page: store.EventPage{Total: 2, Events: []store.AuditEvent{
		{EventID: uuid.New(), OccurredAt: at, Action: "member_removed", ActorEmail: "a@example.com", Target: &target, Details: json.RawMessage(`{"role":"developer"}`)},
		{EventID: uuid.New(), OccurredAt: at, Action: "member_left", ActorEmail: "a@example.com", Details: json.RawMessage(`{}`)},
	}}}
	w := httptest.NewRecorder()
	router(s).ServeHTTP(w, httptest.NewRequest("GET", base, nil))
	var result struct {
		Events []map[string]any `json:"events"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || len(result.Events) != 2 {
		t.Fatalf("body=%s err=%v", w.Body.String(), err)
	}
	if got, ok := result.Events[0]["target"]; !ok || got != target {
		t.Fatalf("target = %v", got)
	}
	if got, ok := result.Events[1]["target"]; !ok || got != nil {
		t.Fatalf("missing target = %v, want JSON null", got)
	}
}

func TestHandlerAcceptsEveryAction(t *testing.T) {
	for _, action := range []string{"member_joined", "member_left", "member_removed", "member_role_changed", "owner_transferred", "secrets_updated"} {
		s := &fakeStore{}
		w := httptest.NewRecorder()
		router(s).ServeHTTP(w, httptest.NewRequest("GET", "/v0/orgs/"+uuid.NewString()+"/events?action="+action, nil))
		if w.Code != 200 || s.filter.Action != action {
			t.Fatalf("%s: status=%d filter=%+v", action, w.Code, s.filter)
		}
	}
}

func TestHandlerPagination(t *testing.T) {
	base := "/v0/orgs/" + uuid.NewString() + "/events"
	entries := make([]store.AuditEvent, 11)
	for i := range entries {
		entries[i] = store.AuditEvent{EventID: uuid.New(), OccurredAt: time.Date(2026, 1, 1, 0, 0, i, 0, time.UTC), Action: "member_joined", ActorEmail: "a@example.com", Details: json.RawMessage(`{}`)}
	}
	s := &fakeStore{page: store.EventPage{Events: entries, Total: 23}}
	w := httptest.NewRecorder()
	router(s).ServeHTTP(w, httptest.NewRequest("GET", base, nil))
	var response struct {
		Events []store.AuditEvent `json:"events"`
		Next   *string            `json:"nextCursor"`
		Total  int                `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || len(response.Events) != 10 || response.Next == nil || response.Total != 23 {
		t.Fatalf("body=%s err=%v", w.Body.String(), err)
	}
	cursor, ok := decodeCursor(*response.Next)
	if !ok || cursor.EventID != entries[9].EventID || !cursor.OccurredAt.Equal(entries[9].OccurredAt) {
		t.Fatalf("cursor=%+v", cursor)
	}
}

func TestInternalKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	path := "/v0/orgs/" + uuid.NewString() + "/events"
	for _, tc := range []struct {
		name, configured, sent string
		status                 int
	}{
		{"correct", "test-key", "test-key", 200},
		{"missing", "test-key", "", 401},
		{"wrong", "test-key", "test-kex", 401},
		{"unconfigured", "", "", 401},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &fakeStore{}
			r := gin.New()
			r.GET("/v0/orgs/:orgId/events", (Handler{Store: s, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Key: tc.configured}).Get)
			req := httptest.NewRequest("GET", path, nil)
			if tc.sent != "" {
				req.Header.Set("X-Internal-Key", tc.sent)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.status || s.called != (tc.status == 200) {
				t.Fatalf("status=%d body=%s called=%v", w.Code, w.Body.String(), s.called)
			}
		})
	}
}
