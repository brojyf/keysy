package middleware

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/brojyf/keysy/api/internal/jwks"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

const (
	accessCookieName = "__Secure-keysy-access"
	cliAccessName    = "keysy-cli-access"
)

type sessionClaims struct {
	jwt.RegisteredClaims
	Email        string         `json:"email"`
	SessionID    string         `json:"session_id"`
	UserMetadata map[string]any `json:"user_metadata"`
}

func OpenCookie(key []byte, value string) (string, error) {
	return openToken(key, value, accessCookieName)
}

func openToken(key []byte, value, name string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return "", err
	}
	sealed, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return "", err
	}
	token, err := aead.Open(nil, nil, sealed, []byte(name))
	return string(token), err
}

func readToken(r *http.Request, key []byte, cookieName string) (token string, isCLI bool, err error) {
	if headers := r.Header.Values("Authorization"); len(headers) != 0 {
		value, isBearer := strings.CutPrefix(headers[0], "Bearer ")
		if len(headers) != 1 || !isBearer {
			return "", true, errors.New("expected one bearer token")
		}
		token, err = openToken(key, value, cliAccessName)
		return token, true, err
	}
	cookies := r.CookiesNamed(cookieName)
	if len(cookies) != 1 {
		return "", false, errors.New("expected one access cookie")
	}
	token, err = OpenCookie(key, cookies[0].Value)
	return token, false, err
}

func AllowCLI(routes map[string]bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetBool("is_cli") && !routes[c.Request.Method+" "+c.FullPath()] {
			Error(c, http.StatusForbidden, "CLI_FORBIDDEN", "The CLI cannot do this. Use the dashboard.")
			return
		}
		c.Next()
	}
}

func Session(key []byte, localHTTP bool, issuer string, keyfunc func(context.Context) jwt.Keyfunc, keysAvailable func() bool) gin.HandlerFunc {
	name := accessCookieName
	if localHTTP {
		name = "keysy-access"
	}
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		token, isCLI, err := readToken(c.Request, key, name)
		if err != nil {
			Error(c, http.StatusUnauthorized, "UNAUTHENTICATED", "Your session is invalid or has expired. Sign in again.")
			return
		}
		claims := &sessionClaims{}
		parsed, err := jwt.ParseWithClaims(token, claims, keyfunc(c.Request.Context()), jwt.WithValidMethods([]string{"ES256"}), jwt.WithIssuer(issuer), jwt.WithAudience("authenticated"), jwt.WithExpirationRequired())
		if err != nil && c.Request.Context().Err() != nil {
			// A JWKS refresh hit the request deadline; Timeout writes the 503.
			c.Abort()
			return
		}
		if errors.Is(err, jwt.ErrTokenUnverifiable) && (!keysAvailable() || errors.Is(err, jwks.ErrUnavailable)) {
			// A failed or rate-limited JWKS lookup does not mean the session is invalid.
			Error(c, http.StatusServiceUnavailable, "KEYS_UNAVAILABLE", "Your session cannot be verified right now. Try again later.")
			return
		}
		if err != nil || !parsed.Valid || claims.Subject == "" || claims.SessionID == "" {
			Error(c, http.StatusUnauthorized, "UNAUTHENTICATED", "Your session is invalid or has expired. Sign in again.")
			return
		}
		avatar, _ := claims.UserMetadata["avatar_url"].(string)
		u, err := url.Parse(avatar)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" {
			avatar = ""
		}
		c.Set("user_id", claims.Subject)
		c.Set("email", claims.Email)
		c.Set("session_id", claims.SessionID)
		c.Set("avatar_url", avatar)
		c.Set("is_cli", isCLI)
		c.Next()
	}
}
