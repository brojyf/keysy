package clilogin

import (
	"context"
	"errors"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/brojyf/keysy/api/internal/org"
	"github.com/gin-gonic/gin"
)

// fakeLogins returns err from every method.
type fakeLogins struct {
	err    error
	called bool
}

func (f *fakeLogins) Authorize(context.Context, string, string) (Authorization, error) {
	f.called = true
	return Authorization{Code: "WDJB-MJHT"}, f.err
}

func (f *fakeLogins) Exchange(context.Context, string, string, string) (string, error) {
	f.called = true
	return "keysy_cli_x", f.err
}

func (f *fakeLogins) DeleteToken(context.Context, string) error {
	f.called = true
	return f.err
}

func TestHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	challenge := strings.Repeat("a", 43)
	authorizeBody := `{"codeChallenge":"` + challenge + `"}`
	exchangeBody := func(verifier, code, device string) string {
		return `{"codeVerifier":"` + verifier + `","code":"` + code + `","deviceName":"` + device + `"}`
	}
	good := exchangeBody(challenge, "WDJB-MJHT", "laptop (macOS)")
	for _, test := range []struct {
		name, method, path, body string
		err                      error
		status                   int
		want                     string
		called                   bool
	}{
		{"authorize", "POST", "/authorize", authorizeBody, nil, 201, `"code":"WDJB-MJHT"`, true},
		{"authorize short challenge", "POST", "/authorize", `{"codeChallenge":"abc"}`, nil, 400, "INVALID_REQUEST", false},
		{"authorize number", "POST", "/authorize", `{"codeChallenge":1}`, nil, 400, "INVALID_REQUEST", false},
		{"authorize other field", "POST", "/authorize", `{"x":"y"}`, nil, 400, "INVALID_REQUEST", false},
		{"authorize query", "POST", "/authorize?x=1", authorizeBody, nil, 400, "INVALID_REQUEST", false},
		{"authorize used", "POST", "/authorize", authorizeBody, ErrLoginUsed, 409, "CLI_LOGIN_USED", true},
		{"authorize deleting", "POST", "/authorize", authorizeBody, org.ErrAccountDeleting, 403, "ACCOUNT_DELETING", true},
		{"authorize failure", "POST", "/authorize", authorizeBody, errors.New("private"), 500, "INTERNAL_ERROR", true},
		{"exchange", "POST", "/token", good, nil, 201, `{"token":"keysy_cli_x"}`, true},
		{"exchange short verifier", "POST", "/token", exchangeBody("abc", "WDJB-MJHT", "laptop"), nil, 400, "INVALID_REQUEST", false},
		{"exchange no code", "POST", "/token", exchangeBody(challenge, "", "laptop"), nil, 400, "INVALID_REQUEST", false},
		{"exchange blank device", "POST", "/token", exchangeBody(challenge, "WDJB-MJHT", "  "), nil, 400, "INVALID_REQUEST", false},
		{"exchange long device", "POST", "/token", exchangeBody(challenge, "WDJB-MJHT", strings.Repeat("d", 101)), nil, 400, "INVALID_REQUEST", false},
		{"exchange bidi device", "POST", "/token", exchangeBody(challenge, "WDJB-MJHT", `a\u202eb`), nil, 400, "INVALID_REQUEST", false},
		{"exchange wrong code", "POST", "/token", good, ErrWrongCode, 400, "CLI_CODE_WRONG", true},
		{"exchange not found", "POST", "/token", good, ErrLoginNotFound, 404, "CLI_LOGIN_NOT_FOUND", true},
		{"exchange failure", "POST", "/token", good, errors.New("private"), 500, "INTERNAL_ERROR", true},
		{"sign out", "DELETE", "/token", "", nil, 204, "", true},
		{"sign out with a body", "DELETE", "/token", "{}", nil, 400, "INVALID_REQUEST", false},
		{"sign out without a CLI token", "DELETE", "/web", "", nil, 400, "INVALID_REQUEST", false},
		{"sign out failure", "DELETE", "/token", "", errors.New("private"), 500, "INTERNAL_ERROR", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			logins := &fakeLogins{err: test.err}
			router := gin.New()
			router.POST("/authorize", Authorize(logins))
			router.POST("/token", Exchange(logins))
			router.DELETE("/token", func(c *gin.Context) { c.Set("cli_token_id", "id") }, SignOut(logins))
			router.DELETE("/web", SignOut(logins))
			request := httptest.NewRequest(test.method, test.path, strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			body := response.Body.String()
			if response.Code != test.status || !strings.Contains(body, test.want) || strings.Contains(body, "private") {
				t.Fatalf("status = %d, body = %s", response.Code, body)
			}
			if logins.called != test.called {
				t.Fatalf("store called = %v, want %v", logins.called, test.called)
			}
		})
	}
}

func TestNewCode(t *testing.T) {
	format := regexp.MustCompile(`^[BCDFGHJKLMNPQRSTVWXZ]{4}-[BCDFGHJKLMNPQRSTVWXZ]{4}$`)
	seen := map[string]bool{}
	for range 1000 {
		code, err := newCode()
		if err != nil || !format.MatchString(code) || seen[code] {
			t.Fatalf("code = %q, repeated = %v, error = %v", code, seen[code], err)
		}
		seen[code] = true
	}
}

// The example in RFC 7636, appendix B.
func TestChallengeOf(t *testing.T) {
	if got := challengeOf("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"); got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("challenge = %q", got)
	}
}
