package secret

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

const testOrgID = "20000000-0000-0000-0000-000000000001"

type fakeSaver struct {
	err     error
	called  bool
	request SaveRequest
}

func (f *fakeSaver) Save(_ context.Context, requestID, callerID, orgID string, request SaveRequest) error {
	f.called, f.request = true, request
	if requestID != "req-1" || callerID != "user-1" || orgID != testOrgID {
		return errors.New("unexpected IDs")
	}
	return f.err
}

func serve(saver Saver, path, contentType, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.PATCH("/v0/orgs/:orgId/secrets", func(c *gin.Context) {
		c.Set("request_id", "req-1")
		c.Set("user_id", "user-1")
	}, Save(saver))
	request := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func errorCode(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", response.Body.String(), err)
	}
	return body.Error.Code
}

func TestSaveSendsTheParsedRequest(t *testing.T) {
	saver := &fakeSaver{}
	response := serve(saver, "/v0/orgs/"+testOrgID+"/secrets", "application/json; charset=utf-8", `{"folder":"production/api","changes":[
		{"key":"OLD_TOKEN","delete":true},
		{"key":"STRIPE_KEY","newKey":"STRIPE_SECRET_KEY","value":"sk_new"},
		{"key":"EMPTY","value":""},
		{"key":"RENAMED","newKey":"OLD_TOKEN"}]}`)
	if response.Code != http.StatusNoContent || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
	}
	changes := saver.request.Changes
	if saver.request.Folder != "production/api" || len(changes) != 4 || !changes[0].Delete ||
		changes[1].NewKey != "STRIPE_SECRET_KEY" || *changes[1].Value != "sk_new" || *changes[2].Value != "" || changes[3].Value != nil {
		t.Fatalf("request = %+v", saver.request)
	}
}

func TestSaveRejectsInvalidRequests(t *testing.T) {
	path := "/v0/orgs/" + testOrgID + "/secrets"
	long := strings.Repeat("a", 64)
	many := `{"key":"K0","value":"v"}` + strings.Repeat(`,{"key":"K0","value":"v"}`, MaxChanges)
	for _, tc := range []struct {
		name, path, contentType, body, code string
		status                              int
	}{
		{"org ID", "/v0/orgs/nope/secrets", "application/json", `{}`, "INVALID_REQUEST", 400},
		{"query", path + "?x=1", "application/json", `{}`, "INVALID_REQUEST", 400},
		{"content type", path, "text/plain", `{}`, "UNSUPPORTED_MEDIA_TYPE", 415},
		{"too large", path, "application/json", `{"folder":"a","changes":[{"key":"A","value":"` + strings.Repeat("x", MaxBodyBytes) + `"}]}`, "INVALID_REQUEST", 413},
		{"not json", path, "application/json", `{`, "INVALID_REQUEST", 400},
		{"unknown field", path, "application/json", `{"folder":"a","changes":[{"key":"A","value":"v"}],"x":1}`, "INVALID_REQUEST", 400},
		{"trailing data", path, "application/json", `{"folder":"a","changes":[{"key":"A","value":"v"}]} {}`, "INVALID_REQUEST", 400},
		{"missing folder", path, "application/json", `{"changes":[{"key":"A","value":"v"}]}`, "INVALID_FOLDER_PATH", 400},
		{"leading slash", path, "application/json", `{"folder":"/a","changes":[{"key":"A","value":"v"}]}`, "INVALID_FOLDER_PATH", 400},
		{"trailing slash", path, "application/json", `{"folder":"a/","changes":[{"key":"A","value":"v"}]}`, "INVALID_FOLDER_PATH", 400},
		{"empty segment", path, "application/json", `{"folder":"a//b","changes":[{"key":"A","value":"v"}]}`, "INVALID_FOLDER_PATH", 400},
		{"uppercase folder", path, "application/json", `{"folder":"Prod","changes":[{"key":"A","value":"v"}]}`, "INVALID_FOLDER_PATH", 400},
		{"long segment", path, "application/json", `{"folder":"` + long + `a","changes":[{"key":"A","value":"v"}]}`, "INVALID_FOLDER_PATH", 400},
		{"long path", path, "application/json", `{"folder":"` + strings.Repeat(long+"/", 8) + `a","changes":[{"key":"A","value":"v"}]}`, "INVALID_FOLDER_PATH", 400},
		{"no changes", path, "application/json", `{"folder":"a","changes":[]}`, "INVALID_REQUEST", 400},
		{"too many changes", path, "application/json", `{"folder":"a","changes":[` + many + `]}`, "INVALID_REQUEST", 400},
		{"lowercase key", path, "application/json", `{"folder":"a","changes":[{"key":"a","value":"v"}]}`, "INVALID_SECRET_KEY", 400},
		{"leading digit", path, "application/json", `{"folder":"a","changes":[{"key":"1A","value":"v"}]}`, "INVALID_SECRET_KEY", 400},
		{"long key", path, "application/json", `{"folder":"a","changes":[{"key":"` + strings.Repeat("A", 65) + `","value":"v"}]}`, "INVALID_SECRET_KEY", 400},
		{"bad new key", path, "application/json", `{"folder":"a","changes":[{"key":"A","newKey":"b"}]}`, "INVALID_SECRET_KEY", 400},
		{"large value", path, "application/json", `{"folder":"a","changes":[{"key":"A","value":"` + strings.Repeat("x", MaxValueBytes+1) + `"}]}`, "SECRET_VALUE_TOO_LARGE", 400},
		{"delete with value", path, "application/json", `{"folder":"a","changes":[{"key":"A","delete":true,"value":"v"}]}`, "INVALID_REQUEST", 400},
		{"delete with new key", path, "application/json", `{"folder":"a","changes":[{"key":"A","delete":true,"newKey":"B"}]}`, "INVALID_REQUEST", 400},
		{"empty change", path, "application/json", `{"folder":"a","changes":[{"key":"A"}]}`, "INVALID_REQUEST", 400},
		{"same new key", path, "application/json", `{"folder":"a","changes":[{"key":"A","newKey":"A"}]}`, "INVALID_REQUEST", 400},
		{"duplicate key", path, "application/json", `{"folder":"a","changes":[{"key":"A","value":"v"},{"key":"A","delete":true}]}`, "INVALID_REQUEST", 400},
		{"duplicate new key", path, "application/json", `{"folder":"a","changes":[{"key":"A","newKey":"C"},{"key":"B","newKey":"C"}]}`, "INVALID_REQUEST", 400},
		{"chain", path, "application/json", `{"folder":"a","changes":[{"key":"A","newKey":"B"},{"key":"B","newKey":"C"}]}`, "INVALID_REQUEST", 400},
		{"swap", path, "application/json", `{"folder":"a","changes":[{"key":"A","newKey":"B"},{"key":"B","newKey":"A"}]}`, "INVALID_REQUEST", 400},
		{"value on new key", path, "application/json", `{"folder":"a","changes":[{"key":"A","newKey":"B"},{"key":"B","value":"v"}]}`, "INVALID_REQUEST", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saver := &fakeSaver{}
			response := serve(saver, tc.path, tc.contentType, tc.body)
			if response.Code != tc.status || errorCode(t, response) != tc.code {
				t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
			}
			if saver.called {
				t.Fatal("the store was called")
			}
		})
	}
}

func TestSaveMapsStoreErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{ErrOrgNotFound, 404, "ORG_NOT_FOUND"},
		{ErrForbidden, 403, "SECRETS_FORBIDDEN"},
		{ErrSecretNotFound, 409, "SECRET_NOT_FOUND"},
		{ErrSecretKeyExists, 409, "SECRET_KEY_EXISTS"},
		{ErrFolderHasChildren, 409, "FOLDER_HAS_SUBFOLDERS"},
		{ErrParentHasSecrets, 409, "PARENT_HAS_SECRETS"},
		{errors.Join(ErrKMSUnavailable, errors.New("timeout")), 503, "SECRETS_UNAVAILABLE"},
		{errors.New("database down"), 500, "INTERNAL_ERROR"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			response := serve(&fakeSaver{err: tc.err}, "/v0/orgs/"+testOrgID+"/secrets", "application/json", `{"folder":"a","changes":[{"key":"A","value":"v"}]}`)
			if response.Code != tc.status || errorCode(t, response) != tc.code {
				t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
			}
		})
	}
}
