package secret

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestStoreListPostgres(t *testing.T) {
	db := openSeeded(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := Store{DB: db, KMS: &fakeKMS{}}
	const secondOrgID = "20000000-0000-0000-0000-000000000002"

	t.Run("an org without secrets lists nothing", func(t *testing.T) {
		got, err := store.List(ctx, ownerID, orgID)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("folders = %#v, err = %v", got, err)
		}
	})

	for _, step := range []struct {
		caller, org, folder string
		changes             []Change
	}{
		{ownerID, orgID, "production/api", []Change{{Key: "Z_KEY", Value: value("z")}, {Key: "A_KEY", Value: value("a")}, {Key: "AB", Value: value("b")}, {Key: "A_A", Value: value("a")}}},
		{ownerID, orgID, "a-b", []Change{{Key: "TOKEN", Value: value("t")}}},
		{ownerID, orgID, "a_b", []Change{{Key: "TOKEN", Value: value("t")}}},
		{ownerID, orgID, "app", []Change{{Key: "TOKEN", Value: value("t")}}},
		{ownerID, orgID, "old", []Change{{Key: "GONE", Value: value("g")}}},
		{ownerID, orgID, "old", []Change{{Key: "GONE", Delete: true}}},
		{otherID, secondOrgID, "elsewhere", []Change{{Key: "OTHER", Value: value("o")}}},
	} {
		if err := store.Save(ctx, "req-1", step.caller, step.org, SaveRequest{Folder: step.folder, Changes: step.changes}); err != nil {
			t.Fatal(err)
		}
	}

	updatedAt := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := db.Exec("UPDATE public.folders SET updated_at = ? WHERE org_id = ?", updatedAt, orgID).Error; err != nil {
		t.Fatal(err)
	}

	t.Run("owner and admin list the folders of their org in order, empty ones too", func(t *testing.T) {
		want := []Folder{{Folder: "a-b", Keys: []string{"TOKEN"}, UpdatedAt: updatedAt}, {Folder: "a_b", Keys: []string{"TOKEN"}, UpdatedAt: updatedAt}, {Folder: "app", Keys: []string{"TOKEN"}, UpdatedAt: updatedAt}, {Folder: "old", Keys: []string{}, UpdatedAt: updatedAt}, {Folder: "production/api", Keys: []string{"AB", "A_A", "A_KEY", "Z_KEY"}, UpdatedAt: updatedAt}}
		for _, caller := range []string{ownerID, adminID} {
			got, err := store.List(ctx, caller, orgID)
			for i := range got {
				got[i].UpdatedAt = got[i].UpdatedAt.UTC()
			}
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("caller %s: folders = %#v, err = %v", caller, got, err)
			}
		}
	})

	t.Run("callers without access get an error", func(t *testing.T) {
		for _, tc := range []struct {
			name, caller, org string
			want              error
		}{
			{"developer", devID, orgID, ErrForbidden},
			{"non-member", otherID, orgID, ErrOrgNotFound},
			{"deleted account", deletedID, orgID, ErrOrgNotFound},
			{"missing org", ownerID, missingID, ErrOrgNotFound},
		} {
			got, err := store.List(ctx, tc.caller, tc.org)
			if !errors.Is(err, tc.want) || got != nil {
				t.Fatalf("%s: folders = %#v, err = %v, want %v", tc.name, got, err, tc.want)
			}
		}
	})

	t.Run("revocation and new secret after the first read", func(t *testing.T) {
		fired := false
		var hookErr error
		const hook = "test:list-revocation"
		if err := db.Callback().Row().After("gorm:row").Register(hook, func(_ *gorm.DB) {
			if fired {
				return
			}
			fired = true
			writer := db.Session(&gorm.Session{NewDB: true}).WithContext(ctx)
			if hookErr = writer.Exec("UPDATE public.members SET role = 'developer' WHERE org_id = ? AND user_id = ?", orgID, adminID).Error; hookErr != nil {
				return
			}
			result := writer.Exec(`INSERT INTO public.secrets (id, folder_id, key, value_ciphertext, wrapped_dek)
				SELECT gen_random_uuid(), id, 'NEW_KEY', ?, ? FROM public.folders WHERE org_id = ? AND path = 'app'`, []byte{1}, []byte{1}, orgID)
			hookErr = result.Error
			if hookErr == nil && result.RowsAffected != 1 {
				hookErr = errors.New("new secret was not inserted")
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer db.Callback().Row().Remove(hook)
		got, err := store.List(ctx, adminID, orgID)
		if !fired || hookErr != nil || err != nil {
			t.Fatalf("hook fired = %v, hook err = %v, list err = %v", fired, hookErr, err)
		}
		for _, folder := range got {
			for _, key := range folder.Keys {
				if key == "NEW_KEY" {
					t.Fatal("list includes a secret created after revocation")
				}
			}
		}
	})
}
