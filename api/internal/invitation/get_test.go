package invitation

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type getStore func(context.Context, string, string) (InviteeInvitation, error)

func (f getStore) GetForInvitee(ctx context.Context, user, id string) (InviteeInvitation, error) {
	return f(ctx, user, id)
}

func TestGet(t *testing.T) {
	const id = "30000000-0000-0000-0000-000000000001"
	for _, tc := range []struct {
		name, id, query, body, code, message string
		err                                  error
		status                               int
		chunked, cancel                      bool
	}{
		{name: "matching", status: 200},
		{name: "invalid ID", id: "invalid", status: 400, code: "INVALID_REQUEST"},
		{name: "query", query: "?x=1", status: 400, code: "INVALID_REQUEST"},
		{name: "body", body: "{}", status: 400, code: "INVALID_REQUEST"},
		{name: "chunked", chunked: true, status: 400, code: "INVALID_REQUEST"},
		{name: "mismatch", err: ErrInvitationAccountMismatch, status: 403, code: "INVITATION_ACCOUNT_MISMATCH", message: "This invitation was sent to a different email address."},
		{name: "not found", err: ErrInvitationNotFound, status: 404, code: "INVITATION_NOT_FOUND", message: "The invitation was not found."},
		{name: "database error", err: errors.New("private"), status: 500, code: "INTERNAL_ERROR", message: "The invitation could not be loaded. Try again later."},
		{name: "canceled", cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			store := getStore(func(got context.Context, user, invitation string) (InviteeInvitation, error) {
				called = true
				if got != ctx || user != "user-123" || invitation != id {
					t.Fatalf("unexpected arguments: %q %q", user, invitation)
				}
				if tc.cancel {
					cancel()
					return InviteeInvitation{}, ctx.Err()
				}
				return InviteeInvitation{ID: id, OrgName: "Acme", Role: "admin", InvitedByEmail: "owner@example.com"}, tc.err
			})
			value := tc.id
			if value == "" {
				value = id
			}
			r := gin.New()
			r.Use(func(c *gin.Context) { c.Set("user_id", "user-123") })
			r.GET("/v0/invitations/:invitationId", Get(store))
			req := httptest.NewRequest(http.MethodGet, "/v0/invitations/"+value+tc.query, strings.NewReader(tc.body)).WithContext(ctx)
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
			if tc.code != "" && (!strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) || !strings.Contains(w.Body.String(), tc.message)) {
				t.Fatal(w.Body.String())
			}
			if tc.status == 403 && (strings.Contains(w.Body.String(), "owner@example.com") || strings.Contains(w.Body.String(), "Acme")) {
				t.Fatal(w.Body.String())
			}
			if tc.status == 200 && w.Body.String() != `{"id":"`+id+`","orgName":"Acme","role":"admin","invitedByEmail":"owner@example.com"}` {
				t.Fatal(w.Body.String())
			}
		})
	}
}
