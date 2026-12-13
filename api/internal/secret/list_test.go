package secret

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeLister struct {
	folders []Folder
	err     error
	called  bool
}

func (f *fakeLister) List(_ context.Context, callerID, orgID string) ([]Folder, error) {
	f.called = true
	if callerID != "user-1" || orgID != testOrgID {
		return nil, errors.New("unexpected IDs")
	}
	return f.folders, f.err
}

func serveList(lister Lister, path, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/v0/orgs/:orgId/secrets", func(c *gin.Context) {
		c.Set("request_id", "req-1")
		c.Set("user_id", "user-1")
	}, List(lister))
	request := httptest.NewRequest(http.MethodGet, path, strings.NewReader(body))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestListReturnsFolders(t *testing.T) {
	for _, tc := range []struct {
		name    string
		folders []Folder
		want    string
	}{
		{"folders", []Folder{{Folder: "production/api", Keys: []string{"DATABASE_URL", "STRIPE_SECRET_KEY"}}, {Folder: "staging", Keys: []string{"TOKEN"}}},
			`[{"folder":"production/api","keys":["DATABASE_URL","STRIPE_SECRET_KEY"]},{"folder":"staging","keys":["TOKEN"]}]`},
		{"no secrets", []Folder{}, `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := serveList(&fakeLister{folders: tc.folders}, "/v0/orgs/"+testOrgID+"/secrets", "")
			if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" || response.Body.String() != tc.want {
				t.Fatalf("status = %d, headers %v, body %s", response.Code, response.Header(), response.Body.String())
			}
		})
	}
}

func TestListRejectsInvalidRequests(t *testing.T) {
	path := "/v0/orgs/" + testOrgID + "/secrets"
	for _, tc := range []struct{ name, path, body string }{
		{"org ID", "/v0/orgs/nope/secrets", ""},
		{"query", path + "?folder=a", ""},
		{"body", path, "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lister := &fakeLister{}
			response := serveList(lister, tc.path, tc.body)
			if response.Code != http.StatusBadRequest || errorCode(t, response) != "INVALID_REQUEST" || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
			}
			if lister.called {
				t.Fatal("the store was called")
			}
		})
	}
}

func TestListMapsStoreErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{ErrOrgNotFound, 404, "ORG_NOT_FOUND"},
		{ErrForbidden, 403, "SECRETS_FORBIDDEN"},
		{errors.New("database down"), 500, "INTERNAL_ERROR"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			response := serveList(&fakeLister{err: tc.err}, "/v0/orgs/"+testOrgID+"/secrets", "")
			if response.Code != tc.status || errorCode(t, response) != tc.code {
				t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
			}
		})
	}
}
