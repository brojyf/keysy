package login

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/oauth2"
)

const (
	oauthCookieName       = "__Host-keysy-oauth"
	cliOAuthCookieName    = "__Host-keysy-cli-oauth"
	accessCookieName      = "__Secure-keysy-access"
	refreshCookieName     = "__Host-keysy-refresh"
	transactionLifetime   = 10 * time.Minute
	refreshCookieLifetime = 30 * 24 * time.Hour
)

var googleErrorPattern = regexp.MustCompile(`^[a-z_]{1,64}$`)

type Options struct {
	CookieDomain string
	OAuth        oauth2.Config
	SupabaseURL  string
	SupabaseKey  string
	WebAppURL    string
	CookieKey    []byte
	HTTPClient   *http.Client
}

type Handler struct {
	cookieDomain string
	oauth        oauth2.Config
	supabaseURL  string
	supabaseKey  string
	webAppURL    string
	webOrigin    string
	cipher       cipher.AEAD
	httpClient   *http.Client
	localHTTP    bool
	now          func() time.Time
}

type transaction struct {
	State     string `json:"state"`
	Verifier  string `json:"verifier"`
	Nonce     string `json:"nonce"`
	IssuedAt  int64  `json:"issuedAt"`
	Challenge string `json:"challenge,omitempty"`
	Port      uint16 `json:"port,omitempty"`
}

func New(options Options) (*Handler, error) {
	if len(options.CookieKey) != 32 {
		return nil, errors.New("OAuth cookie key must contain 32 bytes")
	}
	block, err := aes.NewCipher(options.CookieKey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	redirectURL, err := url.Parse(options.OAuth.RedirectURL)
	if err != nil {
		return nil, err
	}
	webURL, err := url.Parse(options.WebAppURL)
	if err != nil {
		return nil, err
	}
	webHost := strings.ToLower(webURL.Host)
	if (webURL.Scheme == "https" && webURL.Port() == "443") || (webURL.Scheme == "http" && webURL.Port() == "80") {
		webHost = strings.TrimSuffix(webHost, ":"+webURL.Port())
	}
	return &Handler{
		cookieDomain: options.CookieDomain,
		localHTTP:    redirectURL.Scheme == "http" && redirectURL.Hostname() == "localhost",
		oauth:        options.OAuth, supabaseURL: options.SupabaseURL,
		supabaseKey: options.SupabaseKey, webAppURL: options.WebAppURL,
		webOrigin: webURL.Scheme + "://" + webHost,
		cipher:    aead, httpClient: options.HTTPClient, now: time.Now,
	}, nil
}

func (h *Handler) Register(router *gin.Engine) {
	router.GET("/v0/auth/google", h.start)
	router.GET("/v0/auth/callback", h.callback)
	router.POST("/v0/auth/logout", h.dashboardCORS(), h.logout)
	router.OPTIONS("/v0/auth/logout", h.dashboardCORS())
	router.POST("/v0/auth/refresh", h.dashboardCORS(), h.refresh)
	router.OPTIONS("/v0/auth/refresh", h.dashboardCORS())
	router.GET("/v0/auth/cli", h.startCLI)
	router.GET("/v0/auth/cli/done", showCLIDone)
	registerCLIAssets(router)
	router.POST("/v0/auth/cli/token", h.exchangeCLICode)
	router.POST("/v0/auth/cli/refresh", h.refreshCLI)
	router.POST("/v0/auth/cli/logout", h.logoutCLI)
}

func sensitiveResponse(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
}

func (h *Handler) start(c *gin.Context) {
	sensitiveResponse(c)
	if _, err := loginQuery(c.Request, false); err != nil {
		respondError(c, 400, "INVALID_REQUEST", "Check your sign-in request and try again.")
		return
	}
	h.redirectToGoogle(c, transaction{})
}

func (h *Handler) redirectToGoogle(c *gin.Context, tx transaction, options ...oauth2.AuthCodeOption) {
	tx.State = randomToken()
	tx.Verifier = oauth2.GenerateVerifier()
	tx.Nonce = randomToken()
	tx.IssuedAt = h.now().Unix()
	plaintext, err := json.Marshal(tx)
	if err != nil {
		respondError(c, 500, "INTERNAL_ERROR", "Sign-in could not start. Try again later.")
		return
	}
	cookieName := oauthCookieName
	if tx.Challenge != "" {
		cookieName = cliOAuthCookieName
	}
	sealed := h.cipher.Seal(nil, nil, plaintext, []byte(cookieName))
	http.SetCookie(c.Writer, h.newCookie(cookieName, base64.RawURLEncoding.EncodeToString(sealed), int(transactionLifetime.Seconds())))
	nonce := sha256.Sum256([]byte(tx.Nonce))
	location := h.oauth.AuthCodeURL(tx.State, append(options,
		oauth2.S256ChallengeOption(tx.Verifier),
		oauth2.SetAuthURLParam("nonce", hex.EncodeToString(nonce[:])),
	)...)
	c.Redirect(http.StatusFound, location)
}

func (h *Handler) callback(c *gin.Context) {
	sensitiveResponse(c)
	query, err := loginQuery(c.Request, true)
	if err != nil {
		respondError(c, 400, "INVALID_REQUEST", "Check your sign-in request and try again.")
		return
	}
	var tx transaction
	var cookieName string
	for _, name := range []string{oauthCookieName, cliOAuthCookieName} {
		candidate, err := h.readTransaction(c.Request, name)
		if err == nil && subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(candidate.State)) == 1 {
			tx, cookieName = candidate, name
			break
		}
	}
	if cookieName == "" {
		respondError(c, http.StatusBadRequest, "INVALID_LOGIN_TRANSACTION", "Your sign-in session is invalid or expired. Start sign-in again.")
		return
	}
	http.SetCookie(c.Writer, h.newCookie(cookieName, "", -1))
	if query.Has("error") {
		cliError := "access_denied"
		message := "Sign-in was canceled. Start sign-in again."
		if code := query.Get("error"); code != "access_denied" {
			if !googleErrorPattern.MatchString(code) {
				code = "invalid"
			}
			slog.ErrorContext(c.Request.Context(), "google sign-in failed", "code", code)
			cliError = "server_error"
			message = "Google sign-in failed. Try again."
		}
		if tx.Challenge != "" {
			c.Redirect(http.StatusFound, cliCallbackURL(tx, "error", cliError))
			return
		}
		respondError(c, 400, "SIGN_IN_FAILED", message)
		return
	}
	if tx.Challenge != "" {
		h.showCLIConsent(c, tx, query.Get("code"))
		return
	}
	session, ok := h.signIn(c, query.Get("code"), tx.Verifier, tx.Nonce)
	if !ok {
		return
	}
	if !h.setSessionCookies(c.Request.Context(), c.Writer, session) {
		respondError(c, http.StatusBadGateway, "INVALID_PROVIDER_RESPONSE", "Sign-in could not be completed. Try again.")
		return
	}
	c.Redirect(http.StatusSeeOther, h.webAppURL)
}

func (h *Handler) signIn(c *gin.Context, code, verifier, nonce string) (result session, ok bool) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, oauth2.HTTPClient, h.httpClient)
	googleToken, err := h.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		var rejection *oauth2.RetrieveError
		status := http.StatusServiceUnavailable
		if errors.As(err, &rejection) {
			slog.ErrorContext(ctx, "google code exchange failed", "status", rejection.Response.StatusCode, "code", rejection.ErrorCode)
		} else if ctx.Err() != context.Canceled {
			cause := err
			var requestError *url.Error
			if errors.As(err, &requestError) {
				cause = requestError.Err
			}
			slog.ErrorContext(ctx, "google code exchange failed", "error", cause)
		}
		if rejection != nil && rejection.Response.StatusCode >= 400 && rejection.Response.StatusCode < 500 && rejection.Response.StatusCode != 429 {
			status = http.StatusBadRequest
		}
		respondError(c, status, "SIGN_IN_FAILED", "Google sign-in failed. Try again.")
		return session{}, false
	}
	idToken, _ := googleToken.Extra("id_token").(string)
	if idToken == "" {
		slog.ErrorContext(ctx, "google code exchange failed", "reason", "missing_id_token")
		respondError(c, http.StatusBadGateway, "INVALID_PROVIDER_RESPONSE", "Google did not complete sign-in. Try again.")
		return session{}, false
	}
	result, status := h.exchangeIDToken(ctx, idToken, googleToken.AccessToken, nonce, c.Request.UserAgent())
	if status != 0 {
		respondError(c, status, "SIGN_IN_FAILED", "Sign-in failed. Try again.")
		return session{}, false
	}
	return result, true
}

func (h *Handler) setSessionCookies(ctx context.Context, w http.ResponseWriter, session session) bool {
	cookies := []*http.Cookie{
		h.newTokenCookie(accessCookieName, session.AccessToken, session.ExpiresIn),
		h.newTokenCookie(refreshCookieName, session.RefreshToken, int(refreshCookieLifetime.Seconds())),
	}
	for _, cookie := range cookies {
		if cookie.Valid() != nil || len(cookie.String()) > 4096 {
			slog.ErrorContext(ctx, "session cookie rejected", "cookie", cookie.Name, "length", len(cookie.String()))
			return false
		}
	}
	for _, cookie := range cookies {
		http.SetCookie(w, cookie)
	}
	return true
}

func (h *Handler) clearSessionCookies(w http.ResponseWriter) {
	for _, name := range []string{oauthCookieName, accessCookieName, refreshCookieName} {
		http.SetCookie(w, h.newCookie(name, "", -1))
	}
}

func (h *Handler) readTransaction(r *http.Request, name string) (transaction, error) {
	var tx transaction
	cookies := r.CookiesNamed(h.cookieName(name))
	if len(cookies) != 1 {
		return tx, errors.New("expected one OAuth transaction cookie")
	}
	sealed, err := base64.RawURLEncoding.DecodeString(cookies[0].Value)
	if err != nil {
		return tx, err
	}
	plaintext, err := h.cipher.Open(nil, nil, sealed, []byte(name))
	if err != nil {
		return tx, err
	}
	if err := json.Unmarshal(plaintext, &tx); err != nil {
		return tx, err
	}
	age := h.now().Unix() - tx.IssuedAt
	if tx.State == "" || tx.Verifier == "" || tx.Nonce == "" || age < 0 || age >= int64(transactionLifetime.Seconds()) {
		return tx, errors.New("invalid or expired OAuth transaction")
	}
	return tx, nil
}

func randomToken() string {
	return rand.Text()
}

func (h *Handler) cookieName(name string) string {
	if h.localHTTP {
		return strings.TrimPrefix(strings.TrimPrefix(name, "__Host-"), "__Secure-")
	}
	return name
}

func (h *Handler) newCookie(name, value string, maxAge int) *http.Cookie {
	domain := ""
	if name == accessCookieName && !h.localHTTP {
		domain = h.cookieDomain
	}
	return &http.Cookie{Domain: domain, Name: h.cookieName(name), Value: value, Path: "/", Secure: !h.localHTTP, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: maxAge}
}

func respondError(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}
