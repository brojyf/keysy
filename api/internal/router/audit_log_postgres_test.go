package router

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/brojyf/keysy/api/internal/pgtest"
	"github.com/gin-gonic/gin"
)

func TestAuditLogRouterPostgres(t *testing.T) {
	db := pgtest.Open(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("local TCP listener unavailable: %v", err)
	}
	const owner = "10000000-0000-0000-0000-000000000001"
	const org = "20000000-0000-0000-0000-000000000001"
	if err := db.Exec(`INSERT INTO auth.users (id, email) VALUES ('10000000-0000-0000-0000-000000000001', 'owner@example.com');
		INSERT INTO public.orgs (id, name) VALUES ('20000000-0000-0000-0000-000000000001', 'Org');
		INSERT INTO public.members (org_id, user_id, role) VALUES ('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', 'owner')`).Error; err != nil {
		listener.Close()
		t.Fatal(err)
	}
	received := make(chan string, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Get("X-Internal-Key")
		_, _ = io.WriteString(w, `{"events":[],"total":0,"totalCapped":false,"nextCursor":null}`)
	}))
	server.Listener = listener
	server.Start()
	defer server.Close()
	gin.SetMode(gin.TestMode)
	deps := Deps{DB: db, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), AuditURL: server.URL, AuditKey: "router-test-key", Session: func(c *gin.Context) { c.Set("user_id", owner) }}
	w := httptest.NewRecorder()
	New(deps).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v0/orgs/"+org+"/audit-log", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	select {
	case key := <-received:
		if key != deps.AuditKey {
			t.Fatalf("received key=%q, want %q", key, deps.AuditKey)
		}
	default:
		t.Fatal("audit service did not receive a request")
	}
}
