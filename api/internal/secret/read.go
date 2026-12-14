package secret

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/brojyf/keysy/api/internal/kms"
	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Reader interface {
	Read(ctx context.Context, requestID, callerID, orgID, folder, key string) (string, error)
}

// Read handles a single secret value request.
func Read(secrets Reader) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		org, err := uuid.Parse(c.Param("orgId"))
		q, queryErr := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil || queryErr != nil || len(q) != 2 || len(q["folder"]) != 1 || len(q["key"]) != 1 || len(q.Get("folder")) > maxFolderPath || !folderPattern.MatchString(q.Get("folder")) || !keyPattern.MatchString(q.Get("key")) || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid organization ID, folder and key, with no request body.")
			return
		}
		ctx := c.Request.Context()
		value, err := secrets.Read(ctx, c.GetString("request_id"), c.GetString("user_id"), org.String(), q.Get("folder"), q.Get("key"))
		if ctx.Err() != nil {
			return
		}
		switch {
		case err == nil:
			c.JSON(http.StatusOK, gin.H{"value": value})
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrForbidden):
			middleware.Error(c, http.StatusForbidden, "SECRETS_FORBIDDEN", "Only the owner and admins can view secrets.")
		case errors.Is(err, ErrSecretNotFound):
			middleware.Error(c, http.StatusNotFound, "SECRET_NOT_FOUND", "The secret was not found.")
		case errors.Is(err, ErrKMSUnavailable):
			var rate *kms.RateLimitError
			if errors.As(err, &rate) && rate.RetryAfter > 0 {
				c.Header("Retry-After", strconv.Itoa(rate.RetryAfter))
			}
			slog.ErrorContext(ctx, "kms unwrap failed", "error", err)
			middleware.Error(c, http.StatusServiceUnavailable, "SECRETS_UNAVAILABLE", "Secrets can't be loaded right now. Try again later.")
		case errors.Is(err, errSecretOpen):
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The secret could not be loaded. Try again later.")
		default:
			slog.ErrorContext(ctx, "secret read failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The secret could not be loaded. Try again later.")
		}
	}
}

var errSecretOpen = errors.New("secret open failed")

func (s Store) Read(ctx context.Context, requestID, callerID, orgID, folder, key string) (string, error) {
	var rows []struct {
		Role                        string
		ID                          *string
		ValueCiphertext, WrappedDEK []byte
	}
	err := s.DB.WithContext(ctx).Raw(`SELECT members.role, secrets.id, secrets.value_ciphertext, secrets.wrapped_dek
 FROM public.members AS members JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
 LEFT JOIN (public.folders AS folders JOIN public.secrets AS secrets ON secrets.folder_id = folders.id AND secrets.key = ?)
 ON folders.org_id = members.org_id AND folders.path = ? AND members.role IN ('owner', 'admin')
 WHERE members.org_id = ? AND members.user_id = ?`, key, folder, orgID, callerID).Scan(&rows).Error
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", ErrOrgNotFound
	}
	r := rows[0]
	if r.Role != "owner" && r.Role != "admin" {
		return "", ErrForbidden
	}
	if r.ID == nil {
		return "", ErrSecretNotFound
	}
	additionalData := aad(orgID, *r.ID)
	deks, err := s.KMS.Unwrap(ctx, requestID, []kms.UnwrapItem{{WrappedDEK: r.WrappedDEK, AAD: additionalData}})
	for _, dek := range deks {
		defer clear(dek)
	}
	if errors.Is(err, kms.ErrOpenFailed) {
		slog.ErrorContext(ctx, "secret open failed", "secret_id", *r.ID)
		return "", errSecretOpen
	}
	if err != nil {
		return "", errors.Join(ErrKMSUnavailable, err)
	}
	if len(deks) != 1 {
		return "", errors.Join(ErrKMSUnavailable, errors.New("kms unwrap returned wrong item count"))
	}
	value, err := open(r.ValueCiphertext, deks[0], additionalData)
	if err != nil {
		slog.ErrorContext(ctx, "secret open failed", "secret_id", *r.ID)
		return "", errSecretOpen
	}
	return string(value), nil
}
