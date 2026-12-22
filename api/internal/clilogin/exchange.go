package clilogin

import (
	"context"
	"crypto/hmac"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const maxDeviceName = 100

// verifierPattern is the PKCE format (RFC 7636, section 4.1).
var verifierPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// Exchange checks the code, deletes the login, and returns a new token.
// It locks the profile before the login, as account deletion does.
func (s Store) Exchange(ctx context.Context, verifier, code, deviceName string) (string, error) {
	challenge := challengeOf(verifier)
	token := newToken()
	wrongCode := false
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var userID string
		found := tx.Raw("SELECT user_id FROM public.cli_login_requests WHERE code_challenge = ?", challenge).Scan(&userID)
		if found.Error != nil {
			return found.Error
		}
		if found.RowsAffected == 0 {
			return ErrLoginNotFound
		}
		active, err := lockActiveProfile(tx, userID)
		if err != nil {
			return err
		}
		if !active {
			return ErrLoginNotFound
		}
		var login struct {
			CodeHash       []byte
			FailedAttempts int
		}
		locked := tx.Raw(`SELECT code_hash, failed_attempts FROM public.cli_login_requests
			WHERE code_challenge = ? AND user_id = ? AND failed_attempts < ? AND expires_at > now()
			FOR UPDATE`, challenge, userID, MaxFailedAttempts).Scan(&login)
		if locked.Error != nil {
			return locked.Error
		}
		if locked.RowsAffected == 0 {
			return ErrLoginNotFound
		}
		if !hmac.Equal(login.CodeHash, s.hashCode(challenge, code)) {
			// Return nil, because an error would roll back the count.
			wrongCode = true
			return tx.Exec("UPDATE public.cli_login_requests SET failed_attempts = failed_attempts + 1 WHERE code_challenge = ?", challenge).Error
		}
		if err := tx.Exec("DELETE FROM public.cli_login_requests WHERE code_challenge = ?", challenge).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO public.cli_tokens (user_id, token_hash, device_name) VALUES (?, ?, ?)", userID, hashToken(token), deviceName).Error
	})
	if err != nil {
		return "", err
	}
	if wrongCode {
		return "", ErrWrongCode
	}
	return token, nil
}

type Exchanger interface {
	Exchange(ctx context.Context, verifier, code, deviceName string) (string, error)
}

// Exchange handles POST /v0/cli/token. It needs no session: the verifier and the code authenticate the CLI.
func Exchange(logins Exchanger) gin.HandlerFunc {
	return func(c *gin.Context) {
		fields, ok := middleware.ReadJSONFields(c, 3)
		if !ok {
			return
		}
		verifier, code := stringField(fields, "codeVerifier"), stringField(fields, "code")
		deviceName := strings.TrimSpace(stringField(fields, "deviceName"))
		if c.Request.URL.RawQuery != "" || !verifierPattern.MatchString(verifier) || code == "" || !validDeviceName(deviceName) {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Check your request body and try again.")
			return
		}
		token, err := logins.Exchange(c.Request.Context(), verifier, code, deviceName)
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrWrongCode):
			middleware.Error(c, http.StatusBadRequest, "CLI_CODE_WRONG", "The code is wrong. Check it and try again.")
		case errors.Is(err, ErrLoginNotFound):
			middleware.Error(c, http.StatusNotFound, "CLI_LOGIN_NOT_FOUND", "This sign-in is not authorized or has expired. Run `keysy login` again.")
		case err != nil:
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The CLI could not sign in. Try again later.")
		default:
			c.JSON(http.StatusCreated, gin.H{"token": token})
		}
	}
}

// validDeviceName rejects control and bidirectional characters, because the dashboard shows the name.
func validDeviceName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= maxDeviceName &&
		!strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) })
}
