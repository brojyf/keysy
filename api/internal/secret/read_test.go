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

type fakeReader struct {
	value string
	err   error
	args  []string
}

func (f *fakeReader) Read(_ context.Context, requestID, callerID, orgID, folder, key string) (string, error) {
	f.args = []string{requestID, callerID, orgID, folder, key}
	return f.value, f.err
}
func serveRead(f *fakeReader, path, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/v0/orgs/:orgId/secrets/value", func(c *gin.Context) { c.Set("request_id", "req-1"); c.Set("user_id", "user-1") }, Read(f))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, strings.NewReader(body)))
	return w
}
func TestReadHandler(t *testing.T) {
	path := "/v0/orgs/" + testOrgID + "/secrets/value"
	t.Run("success", func(t *testing.T) {
		f := &fakeReader{value: "plaintext"}
		w := serveRead(f, path+"?folder=app%2Fprod&key=TOKEN", "")
		if w.Code != 200 || w.Body.String() != `{"value":"plaintext"}` || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("response: %d %v %s", w.Code, w.Header(), w.Body.String())
		}
		if strings.Join(f.args, "|") != "req-1|user-1|"+testOrgID+"|app/prod|TOKEN" {
			t.Fatalf("args: %v", f.args)
		}
	})
	longFolder := strings.Repeat("a/", 256) + "a"
	for _, tc := range []struct{ name, path, body string }{
		{"org", "/v0/orgs/nope/secrets/value?folder=app&key=TOKEN", ""}, {"missing folder", path + "?key=TOKEN", ""}, {"missing key", path + "?folder=app", ""}, {"repeated folder", path + "?folder=app&folder=app&key=TOKEN", ""}, {"unknown", path + "?folder=app&key=TOKEN&x=1", ""}, {"bad folder", path + "?folder=APP&key=TOKEN", ""}, {"long folder", path + "?folder=" + longFolder + "&key=TOKEN", ""}, {"bad key", path + "?folder=app&key=lower", ""}, {"body", path + "?folder=app&key=TOKEN", "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeReader{}
			w := serveRead(f, tc.path, tc.body)
			if w.Code != 400 || errorCode(t, w) != "INVALID_REQUEST" || w.Header().Get("Cache-Control") != "no-store" || f.args != nil {
				t.Fatalf("response: %d %s", w.Code, w.Body.String())
			}
		})
	}
	for _, tc := range []struct {
		name        string
		err         error
		status      int
		code, retry string
	}{
		{"forbidden", ErrForbidden, 403, "SECRETS_FORBIDDEN", ""}, {"org missing", ErrOrgNotFound, 404, "ORG_NOT_FOUND", ""}, {"secret missing", ErrSecretNotFound, 404, "SECRET_NOT_FOUND", ""}, {"rate", errors.Join(ErrKMSUnavailable, &kms.RateLimitError{RetryAfter: 7}), 503, "SECRETS_UNAVAILABLE", "7"}, {"kms", errors.Join(ErrKMSUnavailable, errors.New("down")), 503, "SECRETS_UNAVAILABLE", ""}, {"open", errSecretOpen, 500, "INTERNAL_ERROR", ""}, {"other", errors.New("database"), 500, "INTERNAL_ERROR", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := serveRead(&fakeReader{err: tc.err}, path+"?folder=app&key=TOKEN", "")
			if w.Code != tc.status || errorCode(t, w) != tc.code || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Retry-After") != tc.retry {
				t.Fatalf("response: %d %v %s", w.Code, w.Header(), w.Body.String())
			}
		})
	}
}
