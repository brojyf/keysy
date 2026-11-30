package invitation

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brojyf/keysy/api/internal/org"
	"github.com/gin-gonic/gin"
)

type acceptStore func(context.Context, string, string) (org.Membership, error)

func (f acceptStore) Accept(ctx context.Context, user, id string) (org.Membership, error) {
	return f(ctx, user, id)
}

func TestAccept(t *testing.T) {
	const id = "30000000-0000-0000-0000-000000000001"
	const orgID = "20000000-0000-0000-0000-000000000001"
	for _, tc := range []struct {
		name, id, query, body, code string
		err                         error
		status                      int
		chunked, cancel             bool
	}{
		{name: "accepted", status: 200},
		{name: "invalid ID", id: "invalid", status: 400, code: "INVALID_REQUEST"},
		{name: "query", query: "?x=1", status: 400, code: "INVALID_REQUEST"},
		{name: "body", body: "{}", status: 400, code: "INVALID_REQUEST"},
		{name: "chunked", chunked: true, status: 400, code: "INVALID_REQUEST"},
		{name: "not found", err: ErrInvitationNotFound, status: 404, code: "INVITATION_NOT_FOUND"},
		{name: "deleting", err: org.ErrAccountDeleting, status: 403, code: "ACCOUNT_DELETING"},
		{name: "database error", err: errors.New("private"), status: 500, code: "INTERNAL_ERROR"},
		{name: "canceled", cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			store := acceptStore(func(got context.Context, user, invitation string) (org.Membership, error) {
				called = true
				if got != ctx || user != "user-123" || invitation != id {
					t.Fatalf("unexpected arguments: %q %q", user, invitation)
				}
				if tc.cancel {
					cancel()
					return org.Membership{}, ctx.Err()
				}
				return org.Membership{ID: orgID, Name: "Acme", Role: "admin", MemberCount: 2}, tc.err
			})
			value := tc.id
			if value == "" {
				value = id
			}
			r := gin.New()
			r.Use(func(c *gin.Context) { c.Set("user_id", "user-123") })
			r.POST("/v0/invitations/:invitationId/accept", Accept(store))
			req := httptest.NewRequest(http.MethodPost, "/v0/invitations/"+value+"/accept"+tc.query, strings.NewReader(tc.body)).WithContext(ctx)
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
			if w.Code != tc.status || called != (tc.status != 400) || strings.Contains(w.Body.String(), "private") {
				t.Fatalf("status=%d called=%v body=%s", w.Code, called, w.Body.String())
			}
			if tc.code != "" && !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
				t.Fatal(w.Body.String())
			}
			if tc.status == 200 && w.Body.String() != `{"id":"`+orgID+`","name":"Acme","role":"admin","memberCount":2}` {
				t.Fatal(w.Body.String())
			}
		})
	}
}
