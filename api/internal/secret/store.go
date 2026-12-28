package secret

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/brojyf/keysy/api/internal/kms"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type KMS interface {
	Wrap(ctx context.Context, requestID string, items []kms.WrapItem) ([][]byte, error)
	Unwrap(ctx context.Context, requestID string, items []kms.UnwrapItem) ([][]byte, error)
}

type Store struct {
	DB  *gorm.DB
	KMS KMS
}

var (
	ErrOrgNotFound       = errors.New("organization not found")
	ErrForbidden         = errors.New("secrets forbidden")
	ErrSecretNotFound    = errors.New("secret not found")
	ErrSecretKeyExists   = errors.New("secret key exists")
	ErrFolderHasChildren = errors.New("folder has subfolders with secrets")
	ErrParentHasSecrets  = errors.New("parent folder has secrets")
	ErrKMSUnavailable    = errors.New("kms unavailable")
)

type Detail struct {
	Note      string `json:"note,omitempty"`
	ExpiresOn string `json:"expiresOn,omitempty"`
}

type Folder struct {
	Folder    string            `json:"folder"`
	Keys      []string          `json:"keys"`
	Details   map[string]Detail `json:"details,omitempty"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

func (s Store) List(ctx context.Context, callerID, orgID string) ([]Folder, error) {
	var rows []struct {
		Role      string
		Path, Key *string
		Note      *string
		ExpiresOn *string
		UpdatedAt *time.Time
	}
	if err := s.DB.WithContext(ctx).Raw(`SELECT members.role, folders.path, secrets.key, folders.updated_at,
			secrets.note, to_char(secrets.expires_on, 'YYYY-MM-DD') AS expires_on
		FROM public.members AS members
		JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
		LEFT JOIN public.folders AS folders ON folders.org_id = members.org_id AND members.role IN ('owner', 'admin')
		LEFT JOIN public.secrets AS secrets ON secrets.folder_id = folders.id
		WHERE members.org_id = ? AND members.user_id = ?
		ORDER BY folders.path COLLATE "C", secrets.key COLLATE "C"`, orgID, callerID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrOrgNotFound
	}
	if rows[0].Role != "owner" && rows[0].Role != "admin" {
		return nil, ErrForbidden
	}
	folders := make([]Folder, 0)
	for _, r := range rows {
		if r.Path == nil {
			continue
		}
		if n := len(folders); n == 0 || folders[n-1].Folder != *r.Path {
			folders = append(folders, Folder{Folder: *r.Path, Keys: []string{}, UpdatedAt: *r.UpdatedAt})
		}
		if r.Key == nil {
			continue
		}
		folder := &folders[len(folders)-1]
		folder.Keys = append(folder.Keys, *r.Key)
		detail := Detail{Note: *r.Note}
		if r.ExpiresOn != nil {
			detail.ExpiresOn = *r.ExpiresOn
		}
		if detail != (Detail{}) {
			if folder.Details == nil {
				folder.Details = map[string]Detail{}
			}
			folder.Details[*r.Key] = detail
		}
	}
	return folders, nil
}

type row struct {
	ID         string
	Key        string
	Ciphertext []byte
	WrappedDEK []byte
	Exists     bool
}

func (s Store) Save(ctx context.Context, requestID, callerID, orgID string, request SaveRequest) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		email, err := lockManager(tx, orgID, callerID)
		if err != nil {
			return err
		}

		var folderIDs []string
		if err := tx.Raw("SELECT id FROM public.folders WHERE org_id = ? AND path = ?", orgID, request.Folder).Scan(&folderIDs).Error; err != nil {
			return err
		}
		existing := map[string]string{}
		if len(folderIDs) == 1 {
			keySet := map[string]bool{}
			var keys []string
			for _, change := range request.Changes {
				if !keySet[change.Key] {
					keySet[change.Key] = true
					keys = append(keys, change.Key)
				}
				if key := change.NewKey; key != "" && !keySet[key] {
					keySet[key] = true
					keys = append(keys, key)
				}
			}
			var rows []struct{ ID, Key string }
			if err := tx.Raw("SELECT id, key FROM public.secrets WHERE folder_id = ? AND key IN ?", folderIDs[0], keys).Scan(&rows).Error; err != nil {
				return err
			}
			for _, r := range rows {
				existing[r.Key] = r.ID
			}
		}

		deleted := map[string]bool{}
		var deletes []string
		creates := false
		for _, change := range request.Changes {
			_, found := existing[change.Key]
			switch {
			case change.Delete:
				if found {
					deleted[change.Key] = true
					deletes = append(deletes, change.Key)
				}
			case (change.NewKey != "" || change.Value == nil) && !found:
				return ErrSecretNotFound
			case change.NewKey == "" && !found:
				creates = true
			}
		}
		for _, change := range request.Changes {
			if _, taken := existing[change.NewKey]; change.NewKey != "" && taken && !deleted[change.NewKey] {
				return ErrSecretKeyExists
			}
		}
		if creates {
			if err := checkFolderRule(tx, orgID, request.Folder); err != nil {
				return err
			}
		}

		var renames, writes []row
		var described []Change
		event := auditDetails{}
		var items []kms.WrapItem
		defer func() {
			for _, item := range items {
				clear(item.DEK)
			}
		}()
		for _, change := range request.Changes {
			if change.Delete {
				continue
			}
			id, found := existing[change.Key]
			if !found {
				id = uuid.NewString()
			}
			key := change.Key
			if change.NewKey != "" {
				key = change.NewKey
				renames = append(renames, row{ID: id, Key: key})
				event.Renamed = append(event.Renamed, auditRenamed{From: change.Key, To: key})
			}
			described = append(described, Change{Key: id, Note: change.Note, ExpiresOn: change.ExpiresOn})
			if change.Value == nil {
				if change.Note != nil || change.ExpiresOn != nil {
					event.Changed = append(event.Changed, key)
				}
				continue
			}
			if found {
				event.Changed = append(event.Changed, key)
			} else {
				event.Added = append(event.Added, key)
			}
			ciphertext, dek, err := seal(*change.Value, aad(orgID, id))
			if err != nil {
				return err
			}
			items = append(items, kms.WrapItem{DEK: dek, AAD: aad(orgID, id)})
			writes = append(writes, row{ID: id, Key: key, Ciphertext: ciphertext, Exists: found})
		}
		if len(items) > 0 {
			wrapped, err := s.KMS.Wrap(ctx, requestID, items)
			if err != nil {
				return errors.Join(ErrKMSUnavailable, err)
			}
			for i := range writes {
				writes[i].WrappedDEK = wrapped[i]
			}
		}
		if len(deletes) > 0 {
			if err := tx.Exec("DELETE FROM public.secrets WHERE folder_id = ? AND key IN ?", folderIDs[0], deletes).Error; err != nil {
				return err
			}
		}
		for _, r := range renames {
			if err := tx.Exec("UPDATE public.secrets SET key = ? WHERE id = ?", r.Key, r.ID).Error; err != nil {
				return err
			}
		}
		if creates && len(folderIDs) == 0 {
			folderIDs = make([]string, 1)
			if err := tx.Raw("INSERT INTO public.folders (org_id, path) VALUES (?, ?) RETURNING id", orgID, request.Folder).Scan(&folderIDs[0]).Error; err != nil {
				return err
			}
		}
		for _, r := range writes {
			query := "INSERT INTO public.secrets (id, folder_id, key, value_ciphertext, wrapped_dek) VALUES (@id, @folder, @key, @ciphertext, @dek)"
			if r.Exists {
				query = "UPDATE public.secrets SET value_ciphertext = @ciphertext, wrapped_dek = @dek WHERE id = @id"
			}
			if err := tx.Exec(query, map[string]any{"id": r.ID, "folder": folderIDs[0], "key": r.Key, "ciphertext": r.Ciphertext, "dek": r.WrappedDEK}).Error; err != nil {
				return err
			}
		}
		for _, change := range described {
			if change.Note != nil {
				if err := tx.Exec("UPDATE public.secrets SET note = ? WHERE id = ?", *change.Note, change.Key).Error; err != nil {
					return err
				}
			}
			if change.ExpiresOn != nil {
				if err := tx.Exec("UPDATE public.secrets SET expires_on = NULLIF(?, '')::date WHERE id = ?", *change.ExpiresOn, change.Key).Error; err != nil {
					return err
				}
			}
		}
		event.Deleted = deletes
		if len(event.Added)+len(event.Changed)+len(event.Renamed)+len(event.Deleted) == 0 {
			return nil
		}
		if err := tx.Exec("UPDATE public.folders SET updated_at = now() WHERE id = ?", folderIDs[0]).Error; err != nil {
			return err
		}
		return recordAuditEvent(tx, orgID, email, request.Folder, event)
	})
}

func lockManager(tx *gorm.DB, orgID, callerID string) (string, error) {
	var orgs []int
	if err := tx.Raw("SELECT 1 FROM public.orgs WHERE id = ? FOR NO KEY UPDATE", orgID).Scan(&orgs).Error; err != nil {
		return "", err
	}
	if len(orgs) == 0 {
		return "", ErrOrgNotFound
	}
	var callers []struct{ Role, Email string }
	if err := tx.Raw(`SELECT members.role, profiles.email FROM public.members AS members
		JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
		WHERE members.org_id = ? AND members.user_id = ? FOR KEY SHARE OF members`, orgID, callerID).Scan(&callers).Error; err != nil {
		return "", err
	}
	if len(callers) == 0 {
		return "", ErrOrgNotFound
	}
	if callers[0].Role != "owner" && callers[0].Role != "admin" {
		return "", ErrForbidden
	}
	return callers[0].Email, nil
}

func checkFolderRule(tx *gorm.DB, orgID, folder string) error {
	var children []int
	if err := tx.Raw("SELECT 1 FROM public.folders WHERE org_id = ? AND starts_with(path, ?) LIMIT 1", orgID, folder+"/").Scan(&children).Error; err != nil {
		return err
	}
	if len(children) > 0 {
		return ErrFolderHasChildren
	}
	segments := strings.Split(folder, "/")
	if len(segments) == 1 {
		return nil
	}
	parents := make([]string, len(segments)-1)
	for i := range parents {
		parents[i] = strings.Join(segments[:i+1], "/")
	}
	var holders []int
	if err := tx.Raw(`SELECT 1 FROM public.folders AS folders JOIN public.secrets AS secrets ON secrets.folder_id = folders.id
		WHERE folders.org_id = ? AND folders.path IN ? LIMIT 1`, orgID, parents).Scan(&holders).Error; err != nil {
		return err
	}
	if len(holders) > 0 {
		return ErrParentHasSecrets
	}
	return nil
}
