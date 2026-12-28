package secret

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/brojyf/keysy/api/internal/auditlog"
	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var ErrFolderNotFound = errors.New("folder not found")

type keyClashError struct{ keys []string }

func (e keyClashError) Error() string { return ErrSecretKeyExists.Error() }

func (e keyClashError) Unwrap() error { return ErrSecretKeyExists }

type MoveRequest struct {
	Keys     []string `json:"keys"`
	Folder   string   `json:"folder"`
	ToFolder string   `json:"toFolder"`
}

func (request MoveRequest) validate() error {
	if !validFolder(request.Folder) || !validFolder(request.ToFolder) {
		return errInvalidFolderPath
	}
	if len(request.Keys) == 0 || len(request.Keys) > MaxChanges {
		return invalid("Send 1 to 1000 keys.")
	}
	seen := map[string]bool{}
	for _, key := range request.Keys {
		if !keyPattern.MatchString(key) {
			return errInvalidSecretKey
		}
		if seen[key] {
			return invalid("Each key can appear only one time.")
		}
		seen[key] = true
	}
	if request.Folder == request.ToFolder {
		return invalid("The target folder must differ from the source folder.")
	}
	return nil
}

type Mover interface {
	Move(ctx context.Context, callerID, orgID string, request MoveRequest) error
}

func Move(secrets Mover) gin.HandlerFunc {
	return func(c *gin.Context) {
		orgID, ok := jsonRequestOrg(c)
		if !ok {
			return
		}
		var request MoveRequest
		err := decodeBody(c.Request, c.Writer, &request)
		if err == nil {
			err = request.validate()
		}
		var invalid requestError
		if errors.As(err, &invalid) {
			middleware.Error(c, invalid.status, invalid.code, invalid.message)
			return
		}
		ctx := c.Request.Context()
		err = secrets.Move(ctx, c.GetString("user_id"), orgID.String(), request)
		if ctx.Err() != nil {
			return
		}
		var clash keyClashError
		switch {
		case err == nil:
			c.Status(http.StatusNoContent)
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrForbidden):
			middleware.Error(c, http.StatusForbidden, "SECRETS_FORBIDDEN", "Only the owner and admins can change secrets.")
		case errors.Is(err, ErrSecretNotFound):
			middleware.Error(c, http.StatusConflict, "SECRET_NOT_FOUND", "A secret you moved is no longer in the folder. Reload and try again.")
		case errors.Is(err, ErrFolderNotFound):
			middleware.Error(c, http.StatusConflict, "FOLDER_NOT_FOUND", "The target folder no longer exists. Reload and try again.")
		case errors.As(err, &clash):
			middleware.Error(c, http.StatusConflict, "SECRET_KEY_EXISTS", "The target folder already has these keys: "+strings.Join(clash.keys, ", ")+".")
		case errors.Is(err, ErrFolderHasChildren):
			middleware.Error(c, http.StatusConflict, "FOLDER_HAS_SUBFOLDERS", "The target folder holds folders. It can't hold secrets.")
		case errors.Is(err, ErrParentHasSecrets):
			middleware.Error(c, http.StatusConflict, "PARENT_HAS_SECRETS", "A parent folder holds secrets. It can't hold folders.")
		default:
			slog.ErrorContext(ctx, "secrets move failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The secrets could not be moved. Try again later.")
		}
	}
}

type moveAuditDetails struct {
	Keys []string `json:"keys"`
	To   string   `json:"to"`
}

func (s Store) Move(ctx context.Context, callerID, orgID string, request MoveRequest) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		email, err := lockManager(tx, orgID, callerID)
		if err != nil {
			return err
		}

		var folders []struct{ ID, Path string }
		if err := tx.Raw("SELECT id, path FROM public.folders WHERE org_id = ? AND path IN ?", orgID, []string{request.Folder, request.ToFolder}).Scan(&folders).Error; err != nil {
			return err
		}
		ids := map[string]string{}
		for _, folder := range folders {
			ids[folder.Path] = folder.ID
		}
		source, target := ids[request.Folder], ids[request.ToFolder]
		if source == "" {
			return ErrSecretNotFound
		}
		var found int64
		if err := tx.Raw("SELECT count(*) FROM public.secrets WHERE folder_id = ? AND key IN ?", source, request.Keys).Scan(&found).Error; err != nil {
			return err
		}
		if found != int64(len(request.Keys)) {
			return ErrSecretNotFound
		}
		if target == "" {
			return ErrFolderNotFound
		}
		var taken []string
		if err := tx.Raw(`SELECT key FROM public.secrets WHERE folder_id = ? AND key IN ? ORDER BY key COLLATE "C"`, target, request.Keys).Scan(&taken).Error; err != nil {
			return err
		}
		if len(taken) > 0 {
			return keyClashError{taken}
		}

		if err := tx.Exec("UPDATE public.secrets SET folder_id = ? WHERE folder_id = ? AND key IN ?", target, source, request.Keys).Error; err != nil {
			return err
		}
		if err := checkFolderRule(tx, orgID, request.ToFolder); err != nil {
			return err
		}
		if err := tx.Exec("UPDATE public.folders SET updated_at = now() WHERE id IN ?", []string{source, target}).Error; err != nil {
			return err
		}
		return auditlog.Record(tx, auditlog.Event{
			OrgID: orgID, Action: "secret_moved", ActorEmail: email, Target: request.Folder,
			Details: moveAuditDetails{Keys: request.Keys, To: request.ToFolder},
		})
	})
}
