package login

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
)

const (
	cliCodeName    = "keysy-cli-code"
	cliAccessName  = "keysy-cli-access"
	cliRefreshName = "keysy-cli-refresh"
)

const maxCLIBody = 16 << 10

var challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type cliCode struct {
	GoogleCode string `json:"g"`
	Verifier   string `json:"v"`
	Nonce      string `json:"n"`
	Challenge  string `json:"c"`
	IssuedAt   int64  `json:"t"`
}

func (h *Handler) startCLI(c *gin.Context) {
	sensitiveResponse(c)
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || len(query) != 1 || len(query["challenge"]) != 1 || !challengePattern.MatchString(query.Get("challenge")) {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "Run `keysy login` again.")
		return
	}
	h.redirectToGoogle(c, query.Get("challenge"), oauth2.SetAuthURLParam("prompt", "select_account"))
}

func (h *Handler) showCLICode(c *gin.Context, tx transaction, googleCode string) {
	content, err := json.Marshal(cliCode{googleCode, tx.Verifier, tx.Nonce, tx.Challenge, tx.IssuedAt})
	if err != nil {
		respondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Sign-in could not be completed. Try again.")
		return
	}
	nonce := rand.Text()
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'nonce-"+nonce+"'; script-src 'nonce-"+nonce+"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Status(http.StatusOK)
	_ = cliPage.Execute(c.Writer, map[string]string{"Code": h.seal(cliCodeName, string(content)), "Nonce": nonce})
}

func (h *Handler) exchangeCLICode(c *gin.Context) {
	var body struct{ Code, CodeVerifier string }
	if !readCLIBody(c, &body) {
		return
	}
	var code cliCode
	content, err := h.openTokenCookie(cliCodeName, body.Code)
	hash := sha256.Sum256([]byte(body.CodeVerifier))
	challenge := base64.RawURLEncoding.EncodeToString(hash[:])
	if err != nil || json.Unmarshal([]byte(content), &code) != nil || subtle.ConstantTimeCompare([]byte(challenge), []byte(code.Challenge)) != 1 {
		respondError(c, http.StatusBadRequest, "CLI_CODE_WRONG", "That code is not correct. Copy the whole code and try again.")
		return
	}
	if age := h.now().Unix() - code.IssuedAt; age < 0 || age >= int64(transactionLifetime/time.Second) {
		respondError(c, http.StatusBadRequest, "CLI_CODE_EXPIRED", "That code has expired. Run `keysy login` again.")
		return
	}
	if session, ok := h.signIn(c, code.GoogleCode, code.Verifier, code.Nonce); ok {
		h.respondCLISession(c, session)
	}
}

func (h *Handler) refreshCLI(c *gin.Context) {
	var body struct{ RefreshToken string }
	if !readCLIBody(c, &body) {
		return
	}
	token, err := h.openTokenCookie(cliRefreshName, body.RefreshToken)
	status := http.StatusBadRequest
	var result session
	if err == nil {
		result, status = h.refreshSession(c.Request.Context(), token, c.Request.UserAgent())
	}
	switch status {
	case 0:
		h.respondCLISession(c, result)
	case http.StatusBadRequest:
		respondError(c, http.StatusUnauthorized, "SESSION_EXPIRED", "Your session has expired. Sign in again.")
	case http.StatusBadGateway:
		respondError(c, http.StatusBadGateway, "INVALID_PROVIDER_RESPONSE", "Your session could not be renewed. Try again.")
	default:
		respondError(c, http.StatusServiceUnavailable, "REFRESH_UNAVAILABLE", "Your session cannot be renewed right now. Try again later.")
	}
}

func (h *Handler) logoutCLI(c *gin.Context) {
	var body struct{ RefreshToken string }
	if !readCLIBody(c, &body) {
		return
	}
	token, err := h.openTokenCookie(cliRefreshName, body.RefreshToken)
	if err != nil {
		respondError(c, http.StatusUnauthorized, "SESSION_EXPIRED", "Your session has expired. Sign in again.")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), logoutTimeout)
	defer cancel()
	refreshed, status := h.refreshSession(ctx, token, c.Request.UserAgent())
	if status == http.StatusBadRequest {
		c.Status(http.StatusNoContent)
		return
	}
	if status == 0 {
		status, err = h.revokeSession(ctx, refreshed.AccessToken)
		if err == nil && status == http.StatusNoContent {
			c.Status(http.StatusNoContent)
			return
		}
		logSignOutFailure(ctx, status, err)
	}
	respondError(c, http.StatusServiceUnavailable, "LOGOUT_UNAVAILABLE", "Sign-out is temporarily unavailable. Try again later.")
}

func (h *Handler) respondCLISession(c *gin.Context, s session) {
	c.JSON(http.StatusOK, gin.H{
		"accessToken":  h.seal(cliAccessName, s.AccessToken),
		"refreshToken": h.seal(cliRefreshName, s.RefreshToken),
		"expiresIn":    s.ExpiresIn,
	})
}

func (h *Handler) seal(name, value string) string {
	return base64.RawURLEncoding.EncodeToString(h.cipher.Seal(nil, nil, []byte(value), []byte(name)))
}

func readCLIBody(c *gin.Context, target any) bool {
	sensitiveResponse(c)
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, maxCLIBody))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(target)
	if err == nil {
		if _, extra := decoder.Token(); !errors.Is(extra, io.EOF) {
			err = errInvalidRequest
		}
	}
	mediaType, _, _ := strings.Cut(c.GetHeader("Content-Type"), ";")
	if err != nil || c.Request.URL.RawQuery != "" || mediaType != "application/json" || len(c.Request.UserAgent()) > 2048 || !printableASCII(c.Request.UserAgent()) {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "Update keysy and try again.")
		return false
	}
	return true
}

var cliPage = template.Must(template.New("cli").Parse(`<!DOCTYPE html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width">
<title>Sign in to the Keysy CLI</title>
<style nonce="{{.Nonce}}">
body { font: 16px/1.5 system-ui, sans-serif; max-width: 32rem; margin: 15vh auto; padding: 0 1rem }
textarea { box-sizing: border-box; width: 100%; height: 9rem; font: 13px monospace; word-break: break-all }
</style>
<h1>Paste this code in your terminal</h1>
<p>Continue only if you ran <code>keysy login</code>. Never send this code to anyone.</p>
<textarea id="code" aria-label="Code" readonly>{{.Code}}</textarea>
<p><button id="copy">Copy code</button></p>
<p>The code works once and expires in 10 minutes.</p>
<script nonce="{{.Nonce}}">
document.getElementById('copy').onclick = async (event) => {
  await navigator.clipboard.writeText(document.getElementById('code').value)
  event.target.textContent = 'Copied'
}
</script>
</html>
`))
