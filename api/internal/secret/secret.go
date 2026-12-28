package secret

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Lister interface {
	List(ctx context.Context, callerID, orgID string) ([]Folder, error)
}

func List(secrets Lister) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, err := uuid.Parse(c.Param("orgId"))
		if err != nil || c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid organization ID without a query string or request body.")
			return
		}
		ctx := c.Request.Context()
		folders, err := secrets.List(ctx, c.GetString("user_id"), orgID.String())
		if ctx.Err() != nil {
			return
		}
		switch {
		case err == nil:
			c.JSON(http.StatusOK, folders)
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrForbidden):
			middleware.Error(c, http.StatusForbidden, "SECRETS_FORBIDDEN", "Only the owner and admins can view secrets.")
		default:
			slog.ErrorContext(ctx, "secrets list failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The secrets could not be loaded. Try again later.")
		}
	}
}

func jsonRequestOrg(c *gin.Context) (uuid.UUID, bool) {
	c.Header("Cache-Control", "no-store")
	orgID, err := uuid.Parse(c.Param("orgId"))
	if err != nil || c.Request.URL.RawQuery != "" {
		middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid organization ID without a query string.")
		return uuid.Nil, false
	}
	if mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type")); err != nil || mediaType != "application/json" {
		middleware.Error(c, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Send the request body as JSON.")
		return uuid.Nil, false
	}
	return orgID, true
}

type Saver interface {
	Save(ctx context.Context, requestID, callerID, orgID string, request SaveRequest) error
}

func Save(secrets Saver) gin.HandlerFunc {
	return func(c *gin.Context) {
		orgID, ok := jsonRequestOrg(c)
		if !ok {
			return
		}
		request, err := readSaveRequest(c.Request, c.Writer)
		var invalid requestError
		if errors.As(err, &invalid) {
			middleware.Error(c, invalid.status, invalid.code, invalid.message)
			return
		}
		ctx := c.Request.Context()
		err = secrets.Save(ctx, c.GetString("request_id"), c.GetString("user_id"), orgID.String(), request)
		if ctx.Err() != nil {
			return
		}
		switch {
		case err == nil:
			c.Status(http.StatusNoContent)
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrForbidden):
			middleware.Error(c, http.StatusForbidden, "SECRETS_FORBIDDEN", "Only the owner and admins can change secrets.")
		case errors.Is(err, ErrSecretNotFound):
			middleware.Error(c, http.StatusConflict, "SECRET_NOT_FOUND", "A secret you renamed no longer exists. Reload and try again.")
		case errors.Is(err, ErrSecretKeyExists):
			middleware.Error(c, http.StatusConflict, "SECRET_KEY_EXISTS", "A secret with the new key already exists. Reload and try again.")
		case errors.Is(err, ErrFolderHasChildren):
			middleware.Error(c, http.StatusConflict, "FOLDER_HAS_SUBFOLDERS", "This folder holds folders. It can't hold secrets.")
		case errors.Is(err, ErrParentHasSecrets):
			middleware.Error(c, http.StatusConflict, "PARENT_HAS_SECRETS", "A parent folder holds secrets. It can't hold folders.")
		case errors.Is(err, ErrKMSUnavailable):
			slog.ErrorContext(ctx, "kms wrap failed", "error", err)
			middleware.Error(c, http.StatusServiceUnavailable, "SECRETS_UNAVAILABLE", "Secrets can't be saved right now. Try again later.")
		default:
			slog.ErrorContext(ctx, "secrets save failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The secrets could not be saved. Try again later.")
		}
	}
}
