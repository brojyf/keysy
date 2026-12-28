package secret

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/kms"
	"github.com/brojyf/keysy/api/internal/pgtest"
	"gorm.io/gorm"
)

const (
	ownerID   = "10000000-0000-0000-0000-000000000001"
	adminID   = "10000000-0000-0000-0000-000000000002"
	devID     = "10000000-0000-0000-0000-000000000003"
	otherID   = "10000000-0000-0000-0000-000000000004"
	deletedID = "10000000-0000-0000-0000-000000000005"
	orgID     = testOrgID
	missingID = "20000000-0000-0000-0000-000000000009"
)

type fakeKMS struct {
	err        error
	calls      int
	unwrapAADs []string
	t          *testing.T
}

func (f *fakeKMS) Wrap(_ context.Context, requestID string, items []kms.WrapItem) ([][]byte, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	wrapped := make([][]byte, len(items))
	for i, item := range items {
		wrapped[i] = append([]byte(item.AAD+"|"), item.DEK...)
	}
	return wrapped, nil
}

type stored struct {
	ID, Folder, Key string
	Ciphertext      []byte
	WrappedDEK      []byte
}

func value(s string) *string { return &s }

func openSeeded(t *testing.T) *gorm.DB {
	t.Helper()
	db := pgtest.Open(t)
	if err := db.Exec(`INSERT INTO auth.users (id, email, raw_user_meta_data) VALUES
			('10000000-0000-0000-0000-000000000001', 'owner@example.com', '{"full_name": "Owner"}'),
			('10000000-0000-0000-0000-000000000002', 'admin@example.com', '{"full_name": "Admin"}'),
			('10000000-0000-0000-0000-000000000003', 'dev@example.com', '{"full_name": "Dev"}'),
			('10000000-0000-0000-0000-000000000004', 'other@example.com', '{"full_name": "Other"}'),
			('10000000-0000-0000-0000-000000000005', 'deleted@example.com', '{"full_name": "Deleted"}');
		UPDATE public.profiles SET deleted_at = now() WHERE id = '10000000-0000-0000-0000-000000000005';
		INSERT INTO public.orgs (id, name) VALUES
			('20000000-0000-0000-0000-000000000001', 'Org'),
			('20000000-0000-0000-0000-000000000002', 'Other');
		INSERT INTO public.members (org_id, user_id, role) VALUES
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', 'owner'),
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'admin'),
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000003', 'developer'),
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000005', 'admin'),
			('20000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000004', 'owner')`).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func TestStoreSavePostgres(t *testing.T) {
	db := openSeeded(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reset := func(t *testing.T) {
		t.Helper()
		if err := db.Exec("DELETE FROM public.folders").Error; err != nil {
			t.Fatal(err)
		}
	}
	rows := func(t *testing.T) []stored {
		t.Helper()
		var result []stored
		if err := db.Raw(`SELECT secrets.id, folders.path AS folder, secrets.key, secrets.value_ciphertext AS ciphertext, secrets.wrapped_dek
			FROM public.secrets JOIN public.folders ON folders.id = secrets.folder_id ORDER BY folders.path, secrets.key`).Scan(&result).Error; err != nil {
			t.Fatal(err)
		}
		return result
	}
	keys := func(t *testing.T) []string {
		t.Helper()
		var result []string
		for _, r := range rows(t) {
			result = append(result, r.Folder+"/"+r.Key)
		}
		return result
	}
	save := func(t *testing.T, store Store, caller, org, folder string, changes ...Change) error {
		t.Helper()
		return store.Save(ctx, "req-1", caller, org, SaveRequest{Folder: folder, Changes: changes})
	}
	mustSave := func(t *testing.T, folder string, changes ...Change) {
		t.Helper()
		if err := save(t, Store{DB: db, KMS: &fakeKMS{}}, ownerID, orgID, folder, changes...); err != nil {
			t.Fatal(err)
		}
	}
	decrypt := func(t *testing.T, r stored) string {
		t.Helper()
		wantAAD := orgID + "/" + r.ID
		prefix, dek, ok := bytes.Cut(r.WrappedDEK, []byte("|"))
		if !ok || string(prefix) != wantAAD {
			t.Fatalf("wrapped DEK AAD = %q, want %q", prefix, wantAAD)
		}
		plaintext, err := openForTest(t, dek, r.Ciphertext, wantAAD)
		if err != nil {
			t.Fatal(err)
		}
		return string(plaintext)
	}

	t.Run("creates the folder and secrets with one kms call", func(t *testing.T) {
		reset(t)
		k := &fakeKMS{}
		if err := save(t, Store{DB: db, KMS: k}, adminID, orgID, "production/api",
			Change{Key: "DATABASE_URL", Value: value("postgres://db")}, Change{Key: "EMPTY", Value: value("")}); err != nil {
			t.Fatal(err)
		}
		got := rows(t)
		if k.calls != 1 || len(got) != 2 || got[0].Folder != "production/api" || decrypt(t, got[0]) != "postgres://db" || decrypt(t, got[1]) != "" {
			t.Fatalf("calls = %d, rows = %+v", k.calls, got)
		}
	})

	t.Run("update keeps the secret ID and replaces the value", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "TOKEN", Value: value("old")})
		before := rows(t)[0]
		mustSave(t, "app", Change{Key: "TOKEN", Value: value("new")})
		after := rows(t)[0]
		if after.ID != before.ID || bytes.Equal(after.WrappedDEK, before.WrappedDEK) || decrypt(t, after) != "new" {
			t.Fatalf("before %+v, after %+v", before, after)
		}
	})

	t.Run("rename keeps the ID and the ciphertext without kms", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "OLD", Value: value("v")})
		before := rows(t)[0]
		k := &fakeKMS{}
		if err := save(t, Store{DB: db, KMS: k}, ownerID, orgID, "app", Change{Key: "OLD", NewKey: "NEW"}); err != nil {
			t.Fatal(err)
		}
		after := rows(t)[0]
		if k.calls != 0 || after.Key != "NEW" || after.ID != before.ID || !bytes.Equal(after.Ciphertext, before.Ciphertext) {
			t.Fatalf("calls = %d, before %+v, after %+v", k.calls, before, after)
		}
	})

	t.Run("rename and set value in one change", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "OLD", Value: value("v1")})
		id := rows(t)[0].ID
		mustSave(t, "app", Change{Key: "OLD", NewKey: "NEW", Value: value("v2")})
		got := rows(t)
		if len(got) != 1 || got[0].Key != "NEW" || got[0].ID != id || decrypt(t, got[0]) != "v2" {
			t.Fatalf("rows = %+v", got)
		}
	})

	t.Run("delete then rename into the deleted name", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "A", Value: value("a")}, Change{Key: "B", Value: value("b")})
		mustSave(t, "app", Change{Key: "B", Delete: true}, Change{Key: "A", NewKey: "B"})
		got := rows(t)
		if len(got) != 1 || got[0].Key != "B" || decrypt(t, got[0]) != "a" {
			t.Fatalf("rows = %+v", got)
		}
	})

	t.Run("deleting a missing key or folder is a no-op", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "A", Value: value("a")})
		mustSave(t, "app", Change{Key: "MISSING", Delete: true})
		mustSave(t, "nowhere", Change{Key: "A", Delete: true})
		if got := keys(t); len(got) != 1 {
			t.Fatalf("keys = %v", got)
		}
	})

	t.Run("deleting the last secret keeps the folder and reuses its ID", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "A", Value: value("a")})
		var before, after []string
		db.Raw("SELECT id FROM public.folders").Scan(&before)
		mustSave(t, "app", Change{Key: "A", Delete: true})
		mustSave(t, "app", Change{Key: "B", Value: value("b")})
		db.Raw("SELECT id FROM public.folders").Scan(&after)
		if len(before) != 1 || len(after) != 1 || before[0] != after[0] {
			t.Fatalf("folders before %v, after %v", before, after)
		}
	})

	t.Run("folder update time follows changed saves", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "A", Value: value("old")})
		mustSave(t, "other", Change{Key: "OTHER", Value: value("v")})
		old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
		for _, tc := range []struct {
			name    string
			changes []Change
			changed bool
		}{
			{"value", []Change{{Key: "A", Value: value("new")}}, true},
			{"rename", []Change{{Key: "A", NewKey: "B"}}, true},
			{"delete", []Change{{Key: "B", Delete: true}}, true},
			{"add to empty folder", []Change{{Key: "C", Value: value("v")}}, true},
			{"missing key", []Change{{Key: "MISSING", Delete: true}}, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := db.Exec("UPDATE public.folders SET updated_at = ? WHERE org_id = ?", old, orgID).Error; err != nil {
					t.Fatal(err)
				}
				mustSave(t, "app", tc.changes...)
				var folders []struct {
					Path      string
					UpdatedAt time.Time
				}
				if err := db.Raw("SELECT path, updated_at FROM public.folders WHERE org_id = ? ORDER BY path", orgID).Scan(&folders).Error; err != nil {
					t.Fatal(err)
				}
				if len(folders) != 2 || folders[0].Path != "app" || folders[1].Path != "other" || folders[0].UpdatedAt.After(old) != tc.changed || (!tc.changed && !folders[0].UpdatedAt.Equal(old)) || !folders[1].UpdatedAt.Equal(old) {
					t.Fatalf("folders = %+v, changed = %v", folders, tc.changed)
				}
			})
		}
		mustSave(t, "missing-folder", Change{Key: "MISSING", Delete: true})
	})

	t.Run("audit failure rolls back folder update time", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "A", Value: value("old")})
		old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
		if err := db.Exec("UPDATE public.folders SET updated_at = ? WHERE org_id = ? AND path = ?", old, orgID, "app").Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("ALTER TABLE public.audit_events ADD CONSTRAINT reject_folder_time_test CHECK (false) NOT VALID").Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Exec("ALTER TABLE public.audit_events DROP CONSTRAINT reject_folder_time_test").Error; err != nil {
				t.Error(err)
			}
		})
		err := save(t, Store{DB: db, KMS: &fakeKMS{}}, ownerID, orgID, "app", Change{Key: "A", NewKey: "B"})
		if err == nil || !strings.Contains(err.Error(), "reject_folder_time_test") {
			t.Fatalf("save error = %v", err)
		}
		var updatedAt time.Time
		if err := db.Raw("SELECT updated_at FROM public.folders WHERE org_id = ? AND path = ?", orgID, "app").Scan(&updatedAt).Error; err != nil {
			t.Fatal(err)
		}
		if !updatedAt.Equal(old) || strings.Join(keys(t), ",") != "app/A" {
			t.Fatalf("updatedAt = %v, keys = %v", updatedAt, keys(t))
		}
	})

	t.Run("conflicts write nothing", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "A", Value: value("a")}, Change{Key: "B", Value: value("b")})
		mustSave(t, "parent/child", Change{Key: "A", Value: value("a")})
		for _, tc := range []struct {
			name, folder string
			changes      []Change
			want         error
		}{
			{"missing rename source", "app", []Change{{Key: "C", Value: value("c")}, {Key: "MISSING", NewKey: "D"}}, ErrSecretNotFound},
			{"rename in a missing folder", "nowhere", []Change{{Key: "A", NewKey: "B"}}, ErrSecretNotFound},
			{"rename target exists", "app", []Change{{Key: "C", Value: value("c")}, {Key: "A", NewKey: "B"}}, ErrSecretKeyExists},
			{"folder holds folders", "parent", []Change{{Key: "X", Value: value("x")}}, ErrFolderHasChildren},
			{"parent holds secrets", "app/sub", []Change{{Key: "X", Value: value("x")}}, ErrParentHasSecrets},
			{"grandparent holds secrets", "parent/child/deep/er", []Change{{Key: "X", Value: value("x")}}, ErrParentHasSecrets},
		} {
			t.Run(tc.name, func(t *testing.T) {
				k := &fakeKMS{}
				if err := save(t, Store{DB: db, KMS: k}, ownerID, orgID, tc.folder, tc.changes...); !errors.Is(err, tc.want) {
					t.Fatalf("err = %v, want %v", err, tc.want)
				}
				if got := strings.Join(keys(t), ","); got != "app/A,app/B,parent/child/A" || k.calls != 0 {
					t.Fatalf("keys = %s, kms calls = %d", got, k.calls)
				}
			})
		}
	})

	t.Run("empty subfolders count and similar prefixes do not", func(t *testing.T) {
		reset(t)
		mustSave(t, "app/sub", Change{Key: "A", Value: value("a")})
		mustSave(t, "ap_", Change{Key: "C", Value: value("c")})
		mustSave(t, "app/sub", Change{Key: "A", Delete: true})
		if err := save(t, Store{DB: db, KMS: &fakeKMS{}}, ownerID, orgID, "app", Change{Key: "B", Value: value("b")}); !errors.Is(err, ErrFolderHasChildren) {
			t.Fatalf("err = %v, want %v", err, ErrFolderHasChildren)
		}
		mustSave(t, "a", Change{Key: "B", Value: value("b")})
		if got := strings.Join(keys(t), ","); got != "a/B,ap_/C" {
			t.Fatalf("keys = %s", got)
		}
	})

	t.Run("updating an existing folder skips the folder rule", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "A", Value: value("a")})
		mustSave(t, "app", Change{Key: "A", Value: value("b")})
	})

	t.Run("callers", func(t *testing.T) {
		for _, tc := range []struct {
			name, caller, org string
			want              error
		}{
			{"developer", devID, orgID, ErrForbidden},
			{"non-member", otherID, orgID, ErrOrgNotFound},
			{"deleted profile", deletedID, orgID, ErrOrgNotFound},
			{"missing org", ownerID, missingID, ErrOrgNotFound},
		} {
			t.Run(tc.name, func(t *testing.T) {
				reset(t)
				k := &fakeKMS{}
				if err := save(t, Store{DB: db, KMS: k}, tc.caller, tc.org, "app", Change{Key: "A", Value: value("a")}); !errors.Is(err, tc.want) {
					t.Fatalf("err = %v, want %v", err, tc.want)
				}
				if len(rows(t)) != 0 || k.calls != 0 {
					t.Fatal("the save wrote rows or called kms")
				}
			})
		}
	})

	t.Run("kms failure rolls back", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "A", Value: value("a")})
		err := save(t, Store{DB: db, KMS: &fakeKMS{err: errors.New("timeout")}}, ownerID, orgID, "app",
			Change{Key: "A", Delete: true}, Change{Key: "B", Value: value("b")})
		if !errors.Is(err, ErrKMSUnavailable) {
			t.Fatalf("err = %v", err)
		}
		if got := strings.Join(keys(t), ","); got != "app/A" {
			t.Fatalf("keys = %s", got)
		}
	})

	t.Run("saves in one org run one at a time", func(t *testing.T) {
		reset(t)
		started := make(chan struct{})
		release := make(chan struct{})
		blocking := blockingKMS{started: started, release: release}
		first := make(chan error, 1)
		go func() {
			first <- Store{DB: db, KMS: blocking}.Save(ctx, "req-1", ownerID, orgID, SaveRequest{Folder: "a/b", Changes: []Change{{Key: "A", Value: value("a")}}})
		}()
		<-started
		second := make(chan error, 1)
		go func() {
			second <- save(t, Store{DB: db, KMS: &fakeKMS{}}, adminID, orgID, "a", Change{Key: "B", Value: value("b")})
		}()
		select {
		case err := <-second:
			t.Fatalf("second save finished while the first held the lock: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		close(release)
		if err := <-first; err != nil {
			t.Fatal(err)
		}
		if err := <-second; !errors.Is(err, ErrFolderHasChildren) {
			t.Fatalf("second err = %v", err)
		}
	})

	t.Run("member changes do not wait for a save", func(t *testing.T) {
		reset(t)
		started := make(chan struct{})
		release := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			done <- Store{DB: db, KMS: blockingKMS{started: started, release: release}}.Save(ctx, "req-1", ownerID, orgID, SaveRequest{Folder: "a", Changes: []Change{{Key: "A", Value: value("a")}}})
		}()
		<-started
		lockCtx, lockCancel := context.WithTimeout(ctx, 2*time.Second)
		defer lockCancel()
		err := db.WithContext(lockCtx).Transaction(func(tx *gorm.DB) error {
			return tx.Exec("SELECT 1 FROM public.orgs WHERE id = ? FOR KEY SHARE", orgID).Error
		})
		close(release)
		if err != nil {
			t.Fatalf("FOR KEY SHARE waited for the save: %v", err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})

	t.Run("orgs are separate", func(t *testing.T) {
		reset(t)
		mustSave(t, "app", Change{Key: "A", Value: value("a")})
		if err := save(t, Store{DB: db, KMS: &fakeKMS{}}, otherID, "20000000-0000-0000-0000-000000000002", "app", Change{Key: "A", NewKey: "B"}); !errors.Is(err, ErrSecretNotFound) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("many changes in one save", func(t *testing.T) {
		reset(t)
		changes := make([]Change, MaxChanges)
		for i := range changes {
			changes[i] = Change{Key: fmt.Sprintf("K%d", i), Value: value("v")}
		}
		mustSave(t, "bulk", changes...)
		if got := len(rows(t)); got != MaxChanges {
			t.Fatalf("rows = %d, want %d", got, MaxChanges)
		}
	})
}

type blockingKMS struct{ started, release chan struct{} }

func (b blockingKMS) Wrap(ctx context.Context, requestID string, items []kms.WrapItem) ([][]byte, error) {
	close(b.started)
	<-b.release
	return (&fakeKMS{}).Wrap(ctx, requestID, items)
}

func (f *fakeKMS) Unwrap(_ context.Context, _ string, items []kms.UnwrapItem) ([][]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	result := make([][]byte, len(items))
	for i, item := range items {
		prefix, dek, ok := bytes.Cut(item.WrappedDEK, []byte("|"))
		if !ok || string(prefix) != item.AAD {
			if f.t != nil {
				f.t.Fatalf("unexpected unwrap AAD: %q", prefix)
			}
			return nil, errors.New("unexpected unwrap AAD")
		}
		f.unwrapAADs = append(f.unwrapAADs, item.AAD)
		result[i] = bytes.Clone(dek)
	}
	return result, nil
}
func (b blockingKMS) Unwrap(ctx context.Context, requestID string, items []kms.UnwrapItem) ([][]byte, error) {
	return (&fakeKMS{}).Unwrap(ctx, requestID, items)
}
