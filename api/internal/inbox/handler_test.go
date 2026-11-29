package inbox

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brojyf/keysy/api/internal/invitation"
	"github.com/gin-gonic/gin"
)

type fakeInvitations func(context.Context, string) ([]invitation.InviteeInvitation, error)

func (f fakeInvitations) ListForInvitee(ctx context.Context, userID string) ([]invitation.InviteeInvitation, error) {
	return f(ctx, userID)
}

func TestList(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, query, body, want string
		status                  int
		items                   []invitation.InviteeInvitation
		err                     error
		chunked, cancel         bool
	}{
		{name: "items", status: 200, items: []invitation.InviteeInvitation{{ID: "id-2", OrgName: "Acme", Role: "admin", InvitedByEmail: "alex@example.com"}, {ID: "id-1", OrgName: "Other", Role: "developer", InvitedByEmail: "sam@example.com"}}, want: `[{"type":"invitation","invitation":{"id":"id-2","orgName":"Acme","role":"admin","invitedByEmail":"alex@example.com"}},{"type":"invitation","invitation":{"id":"id-1","orgName":"Other","role":"developer","invitedByEmail":"sam@example.com"}}]`},
		{name: "empty", status: 200, want: `[]`},
		{name: "query", query: "?x=1", status: 400, want: `{"error":{"code":"INVALID_REQUEST","message":"Remove the query string and request body, then try again."}}`},
		{name: "body", body: "x", status: 400, want: `{"error":{"code":"INVALID_REQUEST","message":"Remove the query string and request body, then try again."}}`},
		{name: "chunked", body: "x", chunked: true, status: 400, want: `{"error":{"code":"INVALID_REQUEST","message":"Remove the query string and request body, then try again."}}`},
		{name: "store error", err: errors.New("private"), status: 500, want: `{"error":{"code":"INTERNAL_ERROR","message":"Your inbox could not be loaded. Try again later."}}`},
		{name: "canceled", cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			r := gin.New()
			r.Use(func(c *gin.Context) { c.Set("user_id", "user-123") })
			r.GET("/v0/me/inbox", List(fakeInvitations(func(got context.Context, userID string) ([]invitation.InviteeInvitation, error) {
				called = true
				if got != ctx || userID != "user-123" {
					t.Fatal("lost request context or authenticated user ID")
				}
				if tc.cancel {
					cancel()
				}
				return tc.items, tc.err
			})))
			req := httptest.NewRequest(http.MethodGet, "/v0/me/inbox"+tc.query, strings.NewReader(tc.body)).WithContext(ctx)
			if tc.chunked {
				req.ContentLength = -1
				req.TransferEncoding = []string{"chunked"}
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing no-store")
			}
			if tc.cancel {
				if !called || w.Body.Len() != 0 || w.Flushed {
					t.Fatal("handler wrote a canceled response")
				}
				return
			}
			if w.Code != tc.status || w.Body.String() != tc.want || called != (tc.status != 400) {
				t.Fatalf("status=%d called=%v body=%s", w.Code, called, w.Body.String())
			}
		})
	}
}
