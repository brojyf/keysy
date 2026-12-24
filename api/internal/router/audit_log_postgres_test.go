package router

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/brojyf/keysy/api/internal/pgtest"
	"github.com/gin-gonic/gin"
)

func TestAuditLogRouterPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const owner = "10000000-0000-0000-0000-000000000001"
	const org = "20000000-0000-0000-0000-000000000001"
	if err := db.Exec(`INSERT INTO auth.users (id, email) VALUES ('10000000-0000-0000-0000-000000000001', 'owner@example.com');
		INSERT INTO public.orgs (id, name) VALUES ('20000000-0000-0000-0000-000000000001', 'Org');
		INSERT INTO public.members (org_id, user_id, role) VALUES ('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', 'owner');
		INSERT INTO public.audit_events (id, org_id, occurred_at, action, actor_email, target, details) VALUES
		('30000000-0000-0000-0000-000000000001', '20000000-0000-0000-0000-000000000001', '2026-01-01T01:00:00.123456+01:00', 'member_left', 'owner@example.com', NULL, '{"role":"admin","account_deleted":true,"member_email":"hidden@example.com"}')`).Error; err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	deps := Deps{DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Session: func(c *gin.Context) { c.Set("user_id", owner) }}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v0/orgs/"+org+"/audit-log?actor=OWNER", nil)
	New(deps).ServeHTTP(w, req)
	const want = `{"events":[{"id":"30000000-0000-0000-0000-000000000001","occurredAt":"2026-01-01T00:00:00.123456Z","action":"member_left","actorEmail":"owner@example.com","target":null,"details":{"accountDeleted":true,"role":"admin"}}],"total":1,"totalCapped":false,"nextCursor":null}`
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Body.String() != want {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}
