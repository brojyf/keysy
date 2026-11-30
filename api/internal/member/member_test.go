package member

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type memberStore func(context.Context, string, string) ([]Member, error)

func (list memberStore) List(ctx context.Context, userID, orgID string) ([]Member, error) {
	return list(ctx, userID, orgID)
}

func (list memberStore) Remove(context.Context, string, string, string) error { return nil }
func (list memberStore) Leave(context.Context, string, string) error          { return nil }

func TestList(t *testing.T) {
	const orgID = "20000000-0000-0000-0000-000000000001"
	ada := Member{UserID: "user-123", Name: "Ada", Email: "ada@example.com", Role: "owner"}
	deleting := Member{UserID: "user-456", Name: "Grace", Email: "grace@example.com", Role: "admin", Deleting: true}
	for _, tc := range []struct {
		name, id, query, body, code, want string
		members                           []Member
		cancel, chunked                   bool
		storeErr                          error
		status                            int
	}{
		{name: "member", id: orgID, members: []Member{ada}, status: 200, want: `[{"userId":"user-123","name":"Ada","email":"ada@example.com","role":"owner","deleting":false}]`},
		{name: "member scheduled for deletion", id: orgID, members: []Member{deleting}, status: 200, want: `[{"userId":"user-456","name":"Grace","email":"grace@example.com","role":"admin","deleting":true}]`},
		{name: "not a member, missing, or deleted", id: orgID, status: 404, code: "ORG_NOT_FOUND"},
		{name: "invalid ID", id: "not-a-uuid", status: 400, code: "INVALID_REQUEST"},
		{name: "query", id: orgID, query: "?role=admin", status: 400, code: "INVALID_REQUEST"},
		{name: "body", id: orgID, body: `{}`, status: 400, code: "INVALID_REQUEST"},
		{name: "chunked", id: orgID, chunked: true, status: 400, code: "INVALID_REQUEST"},
		{name: "database error", id: orgID, storeErr: errors.New("private database details"), status: 500, code: "INTERNAL_ERROR"},
		{name: "canceled", id: orgID, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			store := memberStore(func(got context.Context, userID, gotOrgID string) ([]Member, error) {
				called = true
				if got != ctx || userID != "user-123" || gotOrgID != orgID {
					t.Fatal("lost request context, authenticated user, or target org")
				}
				if tc.cancel {
					cancel()
					return nil, ctx.Err()
				}
				return tc.members, tc.storeErr
			})
			r := gin.New()
			r.Use(func(c *gin.Context) { c.Set("user_id", "user-123") })
			r.GET("/v0/orgs/:orgId/members", List(store))
			req := httptest.NewRequest(http.MethodGet, "/v0/orgs/"+tc.id+"/members"+tc.query, strings.NewReader(tc.body)).WithContext(ctx)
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
			if tc.want != "" && w.Body.String() != tc.want {
				t.Fatal(w.Body.String())
			}
		})
	}
}

type removeStore func(context.Context, string, string, string) error

func (remove removeStore) List(context.Context, string, string) ([]Member, error) { return nil, nil }
func (remove removeStore) Leave(context.Context, string, string) error            { return nil }
func (remove removeStore) Remove(ctx context.Context, callerID, orgID, targetID string) error {
	return remove(ctx, callerID, orgID, targetID)
}

func TestRemove(t *testing.T) {
	const orgID = "20000000-0000-0000-0000-000000000001"
	const targetID = "30000000-0000-0000-0000-000000000001"
	for _, tc := range []struct {
		name, org, target, query, body, code string
		storeErr                             error
		status                               int
		cancel, chunked                      bool
	}{
		{name: "success", org: orgID, target: targetID, status: 204},
		{name: "forbidden", org: orgID, target: targetID, storeErr: ErrRemoveForbidden, status: 403, code: "MEMBER_REMOVE_FORBIDDEN"},
		{name: "missing org", org: orgID, target: targetID, storeErr: ErrOrgNotFound, status: 404, code: "ORG_NOT_FOUND"},
		{name: "missing member", org: orgID, target: targetID, storeErr: ErrMemberNotFound, status: 404, code: "MEMBER_NOT_FOUND"},
		{name: "invalid org", org: "invalid", target: targetID, status: 400, code: "INVALID_REQUEST"},
		{name: "invalid user", org: orgID, target: "invalid", status: 400, code: "INVALID_REQUEST"},
		{name: "query", org: orgID, target: targetID, query: "?x=1", status: 400, code: "INVALID_REQUEST"},
		{name: "body", org: orgID, target: targetID, body: "{}", status: 400, code: "INVALID_REQUEST"},
		{name: "chunked", org: orgID, target: targetID, chunked: true, status: 400, code: "INVALID_REQUEST"},
		{name: "database error", org: orgID, target: targetID, storeErr: errors.New("private database details"), status: 500, code: "INTERNAL_ERROR"},
		{name: "canceled", org: orgID, target: targetID, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			store := removeStore(func(got context.Context, caller, org, target string) error {
				called = true
				if got != ctx || caller != "user-123" || org != orgID || target != targetID {
					t.Fatal("lost request context or IDs")
				}
				if tc.cancel {
					cancel()
					return ctx.Err()
				}
				return tc.storeErr
			})
			r := gin.New()
			r.Use(func(c *gin.Context) { c.Set("user_id", "user-123") })
			r.DELETE("/v0/orgs/:orgId/members/:userId", Remove(store))
			req := httptest.NewRequest(http.MethodDelete, "/v0/orgs/"+tc.org+"/members/"+tc.target+tc.query, strings.NewReader(tc.body)).WithContext(ctx)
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
			if tc.status == 204 && w.Body.Len() != 0 {
				t.Fatal(w.Body.String())
			}
		})
	}
}

func TestCanRemove(t *testing.T) {
	roles := []string{"owner", "admin", "developer"}
	want := [3][3]bool{{false, true, true}, {false, false, true}, {false, false, false}}
	for i, caller := range roles {
		for j, target := range roles {
			if got := canRemove(caller, target); got != want[i][j] {
				t.Errorf("%s -> %s: got %v", caller, target, got)
			}
		}
	}
}

type leaveStore func(context.Context, string, string) error

func (leave leaveStore) List(context.Context, string, string) ([]Member, error) { return nil, nil }
func (leave leaveStore) Remove(context.Context, string, string, string) error   { return nil }
func (leave leaveStore) Leave(ctx context.Context, callerID, orgID string) error {
	return leave(ctx, callerID, orgID)
}

func TestLeave(t *testing.T) {
	const orgID = "20000000-0000-0000-0000-000000000001"
	for _, tc := range []struct {
		name, org, query, body, code string
		storeErr                     error
		status                       int
		cancel, chunked              bool
	}{
		{name: "success", org: orgID, status: 204},
		{name: "missing org", org: orgID, storeErr: ErrOrgNotFound, status: 404, code: "ORG_NOT_FOUND"},
		{name: "owner", org: orgID, storeErr: ErrOwnerCannotLeave, status: 409, code: "ORG_OWNER"},
		{name: "invalid org", org: "invalid", status: 400, code: "INVALID_REQUEST"},
		{name: "query", org: orgID, query: "?x=1", status: 400, code: "INVALID_REQUEST"},
		{name: "body", org: orgID, body: "{}", status: 400, code: "INVALID_REQUEST"},
		{name: "chunked", org: orgID, chunked: true, status: 400, code: "INVALID_REQUEST"},
		{name: "database error", org: orgID, storeErr: errors.New("private database details"), status: 500, code: "INTERNAL_ERROR"},
		{name: "canceled", org: orgID, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			store := leaveStore(func(got context.Context, caller, org string) error {
				called = true
				if got != ctx || caller != "user-123" || org != orgID {
					t.Fatal("lost request context or IDs")
				}
				if tc.cancel {
					cancel()
					return ctx.Err()
				}
				return tc.storeErr
			})
			r := gin.New()
			r.Use(func(c *gin.Context) { c.Set("user_id", "user-123") })
			r.POST("/v0/orgs/:orgId/leave", Leave(store))
			req := httptest.NewRequest(http.MethodPost, "/v0/orgs/"+tc.org+"/leave"+tc.query, strings.NewReader(tc.body)).WithContext(ctx)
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
			if tc.status == 204 && w.Body.Len() != 0 {
				t.Fatal(w.Body.String())
			}
			if tc.status == 409 && strings.Contains(w.Body.String(), `"organizations"`) {
				t.Fatal(w.Body.String())
			}
		})
	}
}

type roleChangeStore func(context.Context, string, string, string, string) (Member, error)

func (change roleChangeStore) ChangeRole(ctx context.Context, callerID, orgID, targetID, role string) (Member, error) {
	return change(ctx, callerID, orgID, targetID, role)
}

func TestChangeRole(t *testing.T) {
	const orgID = "20000000-0000-0000-0000-000000000001"
	const targetID = "30000000-0000-0000-0000-000000000001"
	changed := Member{UserID: targetID, Name: "Sam", Email: "sam@example.com", Role: "admin"}
	for _, tc := range []struct {
		name, org, target, query, contentType, body, code, want, wantRole string
		storeErr                                                          error
		cancel                                                            bool
		status                                                            int
	}{
		{name: "changed", body: `{"role":"admin"}`, wantRole: "admin", status: 200,
			want: `{"userId":"30000000-0000-0000-0000-000000000001","name":"Sam","email":"sam@example.com","role":"admin","deleting":false}`},
		{name: "developer", body: `{"role":"developer"}`, wantRole: "developer", status: 200},
		{name: "invalid org ID", org: "not-a-uuid", body: `{"role":"admin"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "invalid user ID", target: "not-a-uuid", body: `{"role":"admin"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "query", query: "?role=admin", body: `{"role":"admin"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "not JSON", contentType: "text/plain", body: `{"role":"admin"}`, status: 415, code: "UNSUPPORTED_MEDIA_TYPE"},
		{name: "malformed", body: `{"role":`, status: 400, code: "INVALID_REQUEST"},
		{name: "empty object", body: `{}`, status: 400, code: "INVALID_REQUEST"},
		{name: "extra field", body: `{"role":"admin","name":"Sam"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "wrong field", body: `{"roles":"admin"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "null role", body: `{"role":null}`, status: 400, code: "INVALID_REQUEST"},
		{name: "owner role", body: `{"role":"owner"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "uppercase role", body: `{"role":"Admin"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "missing org", body: `{"role":"admin"}`, wantRole: "admin", storeErr: ErrOrgNotFound, status: 404, code: "ORG_NOT_FOUND"},
		{name: "missing member", body: `{"role":"admin"}`, wantRole: "admin", storeErr: ErrMemberNotFound, status: 404, code: "MEMBER_NOT_FOUND"},
		{name: "forbidden", body: `{"role":"admin"}`, wantRole: "admin", storeErr: ErrRoleForbidden, status: 403, code: "MEMBER_ROLE_FORBIDDEN"},
		{name: "deleting", body: `{"role":"admin"}`, wantRole: "admin", storeErr: ErrMemberDeleting, status: 409, code: "MEMBER_DELETING"},
		{name: "database error", body: `{"role":"admin"}`, wantRole: "admin", storeErr: errors.New("private database details"), status: 500, code: "INTERNAL_ERROR"},
		{name: "canceled", body: `{"role":"admin"}`, wantRole: "admin", cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			store := roleChangeStore(func(got context.Context, caller, org, target, role string) (Member, error) {
				called = true
				if got != ctx || caller != "user-123" || org != orgID || target != targetID || role != tc.wantRole {
					t.Fatalf("lost request context, IDs, or role: %q %q %q %q", caller, org, target, role)
				}
				if tc.cancel {
					cancel()
					return Member{}, ctx.Err()
				}
				if tc.storeErr != nil {
					return Member{}, tc.storeErr
				}
				return changed, nil
			})
			org, target, contentType := tc.org, tc.target, tc.contentType
			if org == "" {
				org = orgID
			}
			if target == "" {
				target = targetID
			}
			if contentType == "" {
				contentType = "application/json"
			}
			r := gin.New()
			r.Use(func(c *gin.Context) { c.Set("user_id", "user-123") })
			r.PATCH("/v0/orgs/:orgId/members/:userId", ChangeRole(store))
			req := httptest.NewRequest(http.MethodPatch, "/v0/orgs/"+org+"/members/"+target+tc.query, strings.NewReader(tc.body)).WithContext(ctx)
			req.Header.Set("Content-Type", contentType)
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
			if w.Code != tc.status || called != (tc.wantRole != "") || strings.Contains(w.Body.String(), "private") {
				t.Fatalf("status=%d called=%v body=%s", w.Code, called, w.Body.String())
			}
			if tc.code != "" && !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
				t.Fatal(w.Body.String())
			}
			if tc.want != "" && w.Body.String() != tc.want {
				t.Fatal(w.Body.String())
			}
		})
	}
}

type ownershipTransferStore func(context.Context, string, string, string) error

func (transfer ownershipTransferStore) TransferOwnership(ctx context.Context, callerID, orgID, targetID string) error {
	return transfer(ctx, callerID, orgID, targetID)
}

func TestTransferOwnership(t *testing.T) {
	const orgID = "20000000-0000-0000-0000-000000000001"
	const targetID = "30000000-0000-0000-0000-000000000001"
	for _, tc := range []struct {
		name, org, query, contentType, body, code string
		storeErr                                  error
		called, cancel                            bool
		status                                    int
	}{
		{name: "transferred", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, called: true, status: 204},
		{name: "invalid org ID", org: "not-a-uuid", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "query", query: "?userId=x", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "not JSON", contentType: "text/plain", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, status: 415, code: "UNSUPPORTED_MEDIA_TYPE"},
		{name: "malformed", body: `{"userId":`, status: 400, code: "INVALID_REQUEST"},
		{name: "empty object", body: `{}`, status: 400, code: "INVALID_REQUEST"},
		{name: "extra field", body: `{"userId":"30000000-0000-0000-0000-000000000001","role":"owner"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "wrong field", body: `{"user_id":"30000000-0000-0000-0000-000000000001"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "null user ID", body: `{"userId":null}`, status: 400, code: "INVALID_REQUEST"},
		{name: "number user ID", body: `{"userId":1}`, status: 400, code: "INVALID_REQUEST"},
		{name: "invalid user ID", body: `{"userId":"not-a-uuid"}`, status: 400, code: "INVALID_REQUEST"},
		{name: "missing org", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, called: true, storeErr: ErrOrgNotFound, status: 404, code: "ORG_NOT_FOUND"},
		{name: "missing member", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, called: true, storeErr: ErrMemberNotFound, status: 404, code: "MEMBER_NOT_FOUND"},
		{name: "forbidden", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, called: true, storeErr: ErrTransferForbidden, status: 403, code: "OWNER_TRANSFER_FORBIDDEN"},
		{name: "deleting", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, called: true, storeErr: ErrMemberDeleting, status: 409, code: "MEMBER_DELETING"},
		{name: "database error", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, called: true, storeErr: errors.New("private database details"), status: 500, code: "INTERNAL_ERROR"},
		{name: "canceled", body: `{"userId":"30000000-0000-0000-0000-000000000001"}`, called: true, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			called := false
			store := ownershipTransferStore(func(got context.Context, caller, org, target string) error {
				called = true
				if got != ctx || caller != "user-123" || org != orgID || target != targetID {
					t.Fatalf("lost request context or IDs: %q %q %q", caller, org, target)
				}
				if tc.cancel {
					cancel()
					return ctx.Err()
				}
				return tc.storeErr
			})
			org, contentType := tc.org, tc.contentType
			if org == "" {
				org = orgID
			}
			if contentType == "" {
				contentType = "application/json"
			}
			r := gin.New()
			r.Use(func(c *gin.Context) { c.Set("user_id", "user-123") })
			r.POST("/v0/orgs/:orgId/transfer-ownership", TransferOwnership(store))
			req := httptest.NewRequest(http.MethodPost, "/v0/orgs/"+org+"/transfer-ownership"+tc.query, strings.NewReader(tc.body)).WithContext(ctx)
			req.Header.Set("Content-Type", contentType)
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
			if w.Code != tc.status || called != tc.called || strings.Contains(w.Body.String(), "private") {
				t.Fatalf("status=%d called=%v body=%s", w.Code, called, w.Body.String())
			}
			if tc.code != "" && !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
				t.Fatal(w.Body.String())
			}
			if tc.status == 204 && w.Body.Len() != 0 {
				t.Fatal(w.Body.String())
			}
		})
	}
}
