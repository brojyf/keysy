package secret

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"

	"github.com/brojyf/keysy/api/internal/auditlog"
	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var ErrFolderNotFound = errors.New("folder not found")

type FolderReader interface {
	ReadFolder(ctx context.Context, requestID, callerID, orgID, folder string) (map[string]string, error)
}

// ReadFolder handles GET /v0/orgs/{orgId}/secrets/values. It returns all of a folder's values by key.
func ReadFolder(secrets FolderReader) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		org, err := uuid.Parse(c.Param("orgId"))
		q, queryErr := url.ParseQuery(c.Request.URL.RawQuery)
		folder := q.Get("folder")
		if err != nil || queryErr != nil || len(q) != 1 || len(q["folder"]) != 1 || len(folder) > maxFolderPath || !folderPattern.MatchString(folder) || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid organization ID and folder, with no request body.")
			return
		}
		ctx := c.Request.Context()
		values, err := secrets.ReadFolder(ctx, c.GetString("request_id"), c.GetString("user_id"), org.String(), folder)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			readError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"values": values})
	}
}

// ReadFolder returns every value or none. One statement reads the role and the secrets from one snapshot,
// so the values never mix two saves. It returns no values when it cannot record the audit event.
func (s Store) ReadFolder(ctx context.Context, requestID, callerID, orgID, folder string) (map[string]string, error) {
	var rows []struct {
		Role, Email                 string
		ID, Key                     *string
		ValueCiphertext, WrappedDEK []byte
	}
	if err := s.DB.WithContext(ctx).Raw(`SELECT members.role, profiles.email, secrets.id, secrets.key, secrets.value_ciphertext, secrets.wrapped_dek
		FROM public.members AS members
		JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
		LEFT JOIN (public.folders AS folders JOIN public.secrets AS secrets ON secrets.folder_id = folders.id)
			ON folders.org_id = members.org_id AND folders.path = ? AND members.role IN ('owner', 'admin')
		WHERE members.org_id = ? AND members.user_id = ?`, folder, orgID, callerID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrOrgNotFound
	}
	if rows[0].Role != "owner" && rows[0].Role != "admin" {
		return nil, ErrForbidden
	}
	if rows[0].ID == nil {
		return nil, ErrFolderNotFound
	}
	values := make(map[string]string, len(rows))
	for batch := range slices.Chunk(rows, MaxChanges) {
		secrets := make([]sealed, len(batch))
		for i, r := range batch {
			secrets[i] = sealed{*r.ID, r.ValueCiphertext, r.WrappedDEK}
		}
		plaintexts, err := s.decrypt(ctx, requestID, orgID, secrets)
		if err != nil {
			return nil, err
		}
		for i, r := range batch {
			values[*r.Key] = plaintexts[i]
		}
	}
	if err := auditlog.Record(s.DB.WithContext(ctx), auditlog.Event{
		OrgID: orgID, Action: "secrets_read", ActorEmail: rows[0].Email, Target: folder,
	}); err != nil {
		return nil, err
	}
	return values, nil
}
