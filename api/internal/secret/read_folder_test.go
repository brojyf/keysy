package secret

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brojyf/keysy/api/internal/kms"
	"github.com/gin-gonic/gin"
)

type fakeFolderReader struct {
	err  error
	args []string
}

func (f *fakeFolderReader) ReadFolder(_ context.Context, requestID, callerID, orgID, folder string) (map[string]string, error) {
	f.args = []string{requestID, callerID, orgID, folder}
	return map[string]string{"B": "2", "A": "<1>"}, f.err
}

func TestReadFolderHandler(t *testing.T) {
	path := "/v0/orgs/" + testOrgID + "/secrets/values"
	serve := func(f *fakeFolderReader, path, body string) *httptest.ResponseRecorder {
		gin.SetMode(gin.TestMode)
		r := gin.New()
		r.GET("/v0/orgs/:orgId/secrets/values", func(c *gin.Context) { c.Set("request_id", "req-1"); c.Set("user_id", "user-1") }, ReadFolder(f))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, strings.NewReader(body)))
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
		return w
	}
	f := &fakeFolderReader{}
	if w := serve(f, path+"?folder=app%2Fprod", ""); w.Code != 200 || w.Body.String() != `{"values":{"A":"\u003c1\u003e","B":"2"}}` {
		t.Fatalf("response: %d %s", w.Code, w.Body.String())
	}
	if strings.Join(f.args, "|") != "req-1|user-1|"+testOrgID+"|app/prod" {
		t.Fatalf("args: %v", f.args)
	}
	for _, tc := range []struct{ name, path, body string }{
		{"org", "/v0/orgs/nope/secrets/values?folder=app", ""}, {"missing folder", path, ""}, {"repeated folder", path + "?folder=app&folder=app", ""},
		{"unknown", path + "?folder=app&key=A", ""}, {"bad folder", path + "?folder=APP", ""}, {"long folder", path + "?folder=" + strings.Repeat("a/", 256) + "a", ""}, {"body", path + "?folder=app", "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeFolderReader{}
			if w := serve(f, tc.path, tc.body); w.Code != 400 || errorCode(t, w) != "INVALID_REQUEST" || f.args != nil {
				t.Fatalf("response: %d %s", w.Code, w.Body.String())
			}
		})
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{ErrForbidden, 403, "SECRETS_FORBIDDEN"}, {ErrOrgNotFound, 404, "ORG_NOT_FOUND"}, {ErrFolderNotFound, 404, "FOLDER_NOT_FOUND"},
		{errors.Join(ErrKMSUnavailable, &kms.RateLimitError{RetryAfter: 7}), 503, "SECRETS_UNAVAILABLE"}, {errSecretOpen, 500, "INTERNAL_ERROR"}, {errors.New("database"), 500, "INTERNAL_ERROR"},
	} {
		w := serve(&fakeFolderReader{err: tc.err}, path+"?folder=app", "")
		if w.Code != tc.status || errorCode(t, w) != tc.code || strings.Contains(w.Body.String(), "values") {
			t.Fatalf("%v: %d %s", tc.err, w.Code, w.Body.String())
		}
	}
}
