package clilogin

import (
	"context"
	"errors"
	"net/http"
	"regexp"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/brojyf/keysy/api/internal/org"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// The database checks the same format.
var challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// Authorize stores a login for the user and returns its code. FOR SHARE on the profile makes account
// deletion wait, so deletion also removes this login.
func (s Store) Authorize(ctx context.Context, userID, challenge string) (Authorization, error) {
	code, err := newCode()
	if err != nil {
		return Authorization{}, err
	}
	result := Authorization{Code: code}
	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		active, err := lockActiveProfile(tx, userID)
		if err != nil {
			return err
		}
		if !active {
			return org.ErrAccountDeleting
		}
		inserted := tx.Raw(`INSERT INTO public.cli_login_requests (code_challenge, user_id, code_hash) VALUES (?, ?, ?)
			ON CONFLICT DO NOTHING RETURNING expires_at`, challenge, userID, s.hashCode(challenge, code)).Scan(&result.ExpiresAt)
		if inserted.Error == nil && inserted.RowsAffected == 0 {
			return ErrLoginUsed
		}
		return inserted.Error
	})
	if err != nil {
		return Authorization{}, err
	}
	result.ExpiresAt = result.ExpiresAt.UTC()
	return result, nil
}

// lockActiveProfile reports false when the account is deleted or scheduled for deletion.
func lockActiveProfile(tx *gorm.DB, userID string) (bool, error) {
	var locked int
	result := tx.Raw("SELECT 1 FROM public.profiles WHERE id = ? AND deleted_at IS NULL FOR SHARE", userID).Scan(&locked)
	return result.RowsAffected == 1, result.Error
}

type Authorizer interface {
	Authorize(ctx context.Context, userID, challenge string) (Authorization, error)
}

// Authorize handles POST /v0/cli/authorize for the dashboard.
func Authorize(logins Authorizer) gin.HandlerFunc {
	return func(c *gin.Context) {
		fields, ok := middleware.ReadJSONFields(c, 1)
		if !ok {
			return
		}
		challenge := stringField(fields, "codeChallenge")
		if c.Request.URL.RawQuery != "" || !challengePattern.MatchString(challenge) {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "This sign-in link is not valid. Run `keysy login` again.")
			return
		}
		result, err := logins.Authorize(c.Request.Context(), c.GetString("user_id"), challenge)
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, org.ErrAccountDeleting):
			middleware.Error(c, http.StatusForbidden, "ACCOUNT_DELETING", "Your account is being deleted. Cancel the deletion to sign in to the CLI.")
		case errors.Is(err, ErrLoginUsed):
			middleware.Error(c, http.StatusConflict, "CLI_LOGIN_USED", "This sign-in was already authorized. Run `keysy login` again.")
		case err != nil:
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The CLI could not be authorized. Try again later.")
		default:
			c.JSON(http.StatusCreated, result)
		}
	}
}
