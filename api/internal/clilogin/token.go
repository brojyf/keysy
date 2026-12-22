package clilogin

import (
	"context"
	"net/http"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
)

// FindCLIToken returns the token's owner. It finds nothing for an unknown or idle token and for an
// account scheduled for deletion.
func (s Store) FindCLIToken(ctx context.Context, token string) (middleware.CLIToken, bool, error) {
	var found struct {
		ID, UserID, Email string
		Stale             bool
	}
	db := s.DB.WithContext(ctx)
	result := db.Raw(`SELECT tokens.id, tokens.user_id, profiles.email, tokens.last_used_at < now() - interval '1 hour' AS stale
		FROM public.cli_tokens AS tokens JOIN public.profiles AS profiles ON profiles.id = tokens.user_id
		WHERE tokens.token_hash = ? AND tokens.last_used_at > now() - make_interval(days => ?) AND profiles.deleted_at IS NULL`,
		hashToken(token), tokenIdleDays).Scan(&found)
	if result.Error != nil || result.RowsAffected == 0 {
		return middleware.CLIToken{}, false, result.Error
	}
	// At most one write per hour, so last_used_at can lag real use by an hour.
	if found.Stale {
		if err := db.Exec("UPDATE public.cli_tokens SET last_used_at = now() WHERE id = ?", found.ID).Error; err != nil {
			return middleware.CLIToken{}, false, err
		}
	}
	return middleware.CLIToken{ID: found.ID, UserID: found.UserID, Email: found.Email}, true, nil
}

// DeleteToken succeeds when the token is already gone.
func (s Store) DeleteToken(ctx context.Context, id string) error {
	return s.DB.WithContext(ctx).Exec("DELETE FROM public.cli_tokens WHERE id = ?", id).Error
}

type TokenDeleter interface {
	DeleteToken(ctx context.Context, id string) error
}

// SignOut handles DELETE /v0/cli/token. It deletes the token that made the request.
func SignOut(tokens TokenDeleter) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		id := c.GetString("cli_token_id")
		if id == "" || c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a CLI token without a query string or request body.")
			return
		}
		err := tokens.DeleteToken(c.Request.Context(), id)
		if c.Request.Context().Err() != nil {
			return
		}
		if err != nil {
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The CLI could not sign out. Try again later.")
			return
		}
		c.Status(http.StatusNoContent)
	}
}
