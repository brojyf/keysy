package auditlog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const testOrg = "20000000-0000-0000-0000-000000000001"

type fakeStore struct {
	role    string
	roleErr error
	list    func(context.Context, uuid.UUID, filters) (page, error)
}

func (f fakeStore) Role(context.Context, string, string) (string, error) { return f.role, f.roleErr }

func (s fakeStore) ListEvents(ctx context.Context, orgID uuid.UUID, f filters) (page, error) {
	return s.list(ctx, orgID, f)
}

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
		{base + "?actor=%FF", "", "Use 1 to 255 characters for actor."}, {base + "?q=%00", "", "Use 1 to 512 characters for q."}, {base + "?action=x", "", "Use a valid action."},
		{base + "?from=x", "", "Use an RFC 3339 time for from."}, {base + "?to=x", "", "Use an RFC 3339 time for to."},
		{base + "?from=2026-01-01T00:00:00Z&to=2026-01-01T00:00:00Z", "", "Use a from time before the to time."}, {base + "?after=x", "", "Use a cursor from a previous response."},
	} {
		t.Run(tc.message, func(t *testing.T) {
			w := request(Handler{}, tc.target, tc.body, nil)
			if w.Code != 400 || !strings.Contains(w.Body.String(), tc.message) || !strings.Contains(w.Body.String(), "INVALID_REQUEST") {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
}
func TestAccessAndFilters(t *testing.T) {
	input := url.Values{
		"actor": {"a@example.com"}, "q": {"x"}, "action": {"member_joined"},
		"from": {"2026-01-01T01:00:00+01:00"}, "to": {"2026-01-02T01:00:00+01:00"},
		"after": {encodeCursor(cursor{OccurredAt: time.Date(2026, 1, 3, 0, 0, 0, 123, time.UTC), ID: uuid.MustParse(testOrg)})},
	}
	target := "/v0/orgs/" + testOrg + "/audit-log?" + input.Encode()
	const emptyPage = `{"events":[],"total":0,"totalCapped":false,"nextCursor":null}`
	for _, tc := range []struct {
		role    string
		status  int
		body    string
		queried bool
	}{
		{"", 404, `{"error":{"code":"ORG_NOT_FOUND","message":"The organization was not found."}}`, false},
		{"developer", 200, emptyPage, false},
		{"owner", 200, emptyPage, true},
		{"admin", 200, emptyPage, true},
	} {
		t.Run(tc.role, func(t *testing.T) {
			queried := false
			store := fakeStore{role: tc.role, list: func(_ context.Context, orgID uuid.UUID, f filters) (page, error) {
				queried = true
				if orgID.String() != testOrg || f.Actor != "a@example.com" || f.Query != "x" || f.Action != "member_joined" ||
					f.From == nil || f.From.Format(time.RFC3339Nano) != "2026-01-01T00:00:00Z" ||
					f.To == nil || f.To.Format(time.RFC3339Nano) != "2026-01-02T00:00:00Z" ||
					f.After == nil || f.After.ID.String() != testOrg || f.After.OccurredAt.Format(time.RFC3339Nano) != "2026-01-03T00:00:00.000000123Z" {
					t.Fatalf("org=%s filters=%+v", orgID, f)
				}
				return page{Events: []event{}}, nil
			}}
			w := request(Handler{Store: store}, target, "", nil)
			if w.Code != tc.status || w.Body.String() != tc.body || w.Header().Get("Cache-Control") != "no-store" || queried != tc.queried {
				t.Fatalf("status=%d body=%s queried=%v", w.Code, w.Body.String(), queried)
			}
		})
	}
}

func TestDetailsMapping(t *testing.T) {
	raw := map[string]json.RawMessage{"role": json.RawMessage(`"developer"`), "member_email": json.RawMessage(`"member"`), "invited_by_email": json.RawMessage(`"inviter"`), "account_deleted": json.RawMessage(`false`), "secret": json.RawMessage(`"hidden"`),
		"added": json.RawMessage(`["A"]`), "changed": json.RawMessage(`["B"]`), "renamed": json.RawMessage(`[{"from":"C","to":"D"}]`), "deleted": json.RawMessage(`["E"]`), "folder": json.RawMessage(`"app"`),
		"keys": json.RawMessage(`["F"]`), "to": json.RawMessage(`"worker"`)}
	for _, tc := range []struct {
		action string
		want   string
	}{{"member_joined", `{"role":"developer"}`}, {"member_left", `{"accountDeleted":false,"role":"developer"}`}, {"member_removed", `{"role":"developer"}`}, {"member_role_changed", `{"role":"developer"}`}, {"owner_transferred", `{}`},
		{"secrets_updated", `{"added":["A"],"changed":["B"],"deleted":["E"],"renamed":[{"from":"C","to":"D"}]}`}, {"secret_moved", `{"keys":["F"],"to":"worker"}`}, {"unknown", `{}`}} {
		b, _ := json.Marshal(mapDetails(tc.action, raw))
		if string(b) != tc.want {
			t.Errorf("%s: %s", tc.action, b)
		}
	}
	if len(mapDetails("member_left", nil)) != 0 {
		t.Fatal("missing fields were added")
	}
}

func TestAuditLogResponse(t *testing.T) {
	target := "member@example.com"
	store := fakeStore{role: "owner", list: func(context.Context, uuid.UUID, filters) (page, error) {
		return page{Total: 2, Events: []event{
			{ID: "30000000-0000-0000-0000-000000000002", OccurredAt: "2026-01-01T00:00:00Z", Action: "member_removed", ActorEmail: "owner@example.com", Target: &target,
				Details: map[string]json.RawMessage{"role": json.RawMessage(`"developer"`), "member_email": json.RawMessage(`"hidden@example.com"`)}},
			{ID: "30000000-0000-0000-0000-000000000001", OccurredAt: "2026-01-01T00:00:00Z", Action: "member_left", ActorEmail: "member@example.com"},
		}}, nil
	}}
	w := request(Handler{Store: store}, "/v0/orgs/"+testOrg+"/audit-log", "", nil)
	const want = `{"events":[{"id":"30000000-0000-0000-0000-000000000002","occurredAt":"2026-01-01T00:00:00Z","action":"member_removed","actorEmail":"owner@example.com","target":"member@example.com","details":{"role":"developer"}},{"id":"30000000-0000-0000-0000-000000000001","occurredAt":"2026-01-01T00:00:00Z","action":"member_left","actorEmail":"member@example.com","target":null,"details":{}}],"total":2,"totalCapped":false,"nextCursor":null}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestCanceledAuditLog(t *testing.T) {
	for _, duringQuery := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		store := fakeStore{role: "owner"}
		if duringQuery {
			store.list = func(ctx context.Context, _ uuid.UUID, _ filters) (page, error) {
				cancel()
				return page{}, ctx.Err()
			}
		} else {
			cancel()
			store.roleErr = errors.New("failed")
		}
		var logs bytes.Buffer
		h := Handler{Store: store, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}
		w := request(h, "/v0/orgs/"+testOrg+"/audit-log", "", ctx)
		if ctx.Err() == nil || w.Body.Len() != 0 || logs.Len() != 0 {
			t.Fatalf("duringQuery=%v context=%v body=%s log=%s", duringQuery, ctx.Err(), w.Body.String(), logs.String())
		}
	}
}

func TestErrorLogging(t *testing.T) {
	const email = "private@example.com"
	target := "/v0/orgs/" + testOrg + "/audit-log?actor=" + url.QueryEscape(email)
	for _, tc := range []struct {
		message, cause string
		role           string
	}{
		{"audit role lookup failed", "role lookup unavailable", ""},
		{"audit log query failed", "audit query unavailable", "owner"},
	} {
		t.Run(tc.message, func(t *testing.T) {
			var logs bytes.Buffer
			store := fakeStore{role: tc.role}
			if tc.role == "" {
				store.roleErr = errors.New(tc.cause)
			} else {
				store.list = func(context.Context, uuid.UUID, filters) (page, error) { return page{}, errors.New(tc.cause) }
			}
			w := request(Handler{Store: store, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}, target, "", nil)
			const want = `{"error":{"code":"INTERNAL_ERROR","message":"The audit log could not be loaded. Try again later."}}`
			var entry map[string]any
			if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
				t.Fatalf("log=%q: %v", logs.String(), err)
			}
			if w.Code != 500 || w.Body.String() != want || entry["level"] != "ERROR" || entry["msg"] != tc.message || entry["error"] != tc.cause {
				t.Fatalf("status=%d body=%s log=%s", w.Code, w.Body.String(), logs.String())
			}
			if strings.Contains(logs.String(), email) || strings.Contains(logs.String(), url.QueryEscape(email)) {
				t.Fatalf("private value in log: %s", logs.String())
			}
		})
	}
}
