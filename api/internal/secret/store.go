package secret

import (
	"context"
	"errors"
	"strings"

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

// Folder is a folder that holds at least one secret, with its keys in order.
type Folder struct {
	Folder string   `json:"folder"`
	Keys   []string `json:"keys"`
}

// List returns the org's folders that hold secrets, ordered by path, with their keys ordered.
// Only the Owner and Admins can list. One statement reads the role and list from one snapshot.
func (s Store) List(ctx context.Context, callerID, orgID string) ([]Folder, error) {
	// One snapshot needs no transaction or lock. The inner join hides empty folders.
	// COLLATE "C" sorts by bytes, so the order does not depend on the database locale.
	var rows []struct {
		Role      string
		Path, Key *string
	}
	if err := s.DB.WithContext(ctx).Raw(`SELECT members.role, folders.path, secrets.key
		FROM public.members AS members
		JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
		LEFT JOIN (public.folders AS folders JOIN public.secrets AS secrets ON secrets.folder_id = folders.id)
			ON folders.org_id = members.org_id AND members.role IN ('owner', 'admin')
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
			folders = append(folders, Folder{Folder: *r.Path})
		}
		folders[len(folders)-1].Keys = append(folders[len(folders)-1].Keys, *r.Key)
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

// Save applies one folder's changes in one transaction: deletes, then renames, then values.
// Only the Owner and Admins can save; Developers get access through services later.
// The org row lock (FOR NO KEY UPDATE) serializes saves per org, so the folder rule checks see every
// committed save. It does not block member changes, which take FOR KEY SHARE on the same row.
// kms wraps the DEKs inside the transaction, because an existing secret keeps its ID and its AAD needs that ID.
func (s Store) Save(ctx context.Context, requestID, callerID, orgID string, request SaveRequest) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var orgs []int
		if err := tx.Raw("SELECT 1 FROM public.orgs WHERE id = ? FOR NO KEY UPDATE", orgID).Scan(&orgs).Error; err != nil {
			return err
		}
		if len(orgs) == 0 {
			return ErrOrgNotFound
		}
		// FOR KEY SHARE makes a member removal wait for this save, or this save see the removal.
		var callers []struct{ Role, Email string }
		if err := tx.Raw(`SELECT members.role, profiles.email FROM public.members AS members
			JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
			WHERE members.org_id = ? AND members.user_id = ? FOR KEY SHARE OF members`, orgID, callerID).Scan(&callers).Error; err != nil {
			return err
		}
		if len(callers) == 0 {
			return ErrOrgNotFound
		}
		if callers[0].Role != "owner" && callers[0].Role != "admin" {
			return ErrForbidden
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
			case change.NewKey != "" && !found:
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
			if change.Value == nil {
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
		// The org lock serializes saves, so no other save can create this folder now.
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
		event.Deleted = deletes
		return recordAuditEvent(tx, orgID, callers[0].Email, request.Folder, event)
	})
}

// checkFolderRule enforces that a folder holds secrets or subfolders, not both.
// Empty folders are hidden, so only folders that hold secrets count.
func checkFolderRule(tx *gorm.DB, orgID, folder string) error {
	var children []int
	if err := tx.Raw(`SELECT 1 FROM public.folders AS folders JOIN public.secrets AS secrets ON secrets.folder_id = folders.id
		WHERE folders.org_id = ? AND starts_with(folders.path, ?) LIMIT 1`, orgID, folder+"/").Scan(&children).Error; err != nil {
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
