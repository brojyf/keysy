package secret

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/kms"
)

func TestStoreReadPostgres(t *testing.T) {
	db := openSeeded(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	k := &fakeKMS{t: t}
	store := Store{DB: db, KMS: k}
	const otherOrg = "20000000-0000-0000-0000-000000000002"
	save := func(caller, org, folder, key, v string) {
		t.Helper()
		if err := store.Save(ctx, "req", caller, org, SaveRequest{Folder: folder, Changes: []Change{{Key: key, Value: value(v)}}}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(caller, org, folder, key string) (string, error) {
		return store.Read(ctx, "req", caller, org, folder, key)
	}
	save(ownerID, orgID, "app", "TOKEN", "first")
	save(otherID, otherOrg, "elsewhere", "TOKEN", "other")
	var id string
	if err := db.Raw("SELECT secrets.id FROM public.secrets JOIN public.folders ON folders.id = secrets.folder_id WHERE folders.org_id = ? AND folders.path = ? AND secrets.key = ?", orgID, "app", "TOKEN").Scan(&id).Error; err != nil || id == "" {
		t.Fatalf("id %q: %v", id, err)
	}
	for _, caller := range []string{ownerID, adminID} {
		got, err := read(caller, orgID, "app", "TOKEN")
		if err != nil || got != "first" {
			t.Fatalf("read: %q %v", got, err)
		}
	}
	if len(k.unwrapAADs) != 2 || k.unwrapAADs[0] != orgID+"/"+id || k.unwrapAADs[1] != orgID+"/"+id {
		t.Fatalf("AADs: %v", k.unwrapAADs)
	}
	save(ownerID, orgID, "app", "TOKEN", "latest")
	if got, err := read(ownerID, orgID, "app", "TOKEN"); err != nil || got != "latest" {
		t.Fatalf("latest: %q %v", got, err)
	}
	for _, tc := range []struct {
		name, caller, folder, key string
		want                      error
	}{{"developer", devID, "app", "TOKEN", ErrForbidden}, {"non-member", otherID, "app", "TOKEN", ErrOrgNotFound}, {"deleted", deletedID, "app", "TOKEN", ErrOrgNotFound}, {"missing key", ownerID, "app", "MISSING", ErrSecretNotFound}, {"missing folder", ownerID, "missing", "TOKEN", ErrSecretNotFound}, {"other org folder", ownerID, "elsewhere", "TOKEN", ErrSecretNotFound}} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := read(tc.caller, orgID, tc.folder, tc.key)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
	k.err = kms.ErrOpenFailed
	if _, err := read(ownerID, orgID, "app", "TOKEN"); !errors.Is(err, errSecretOpen) {
		t.Fatalf("open failure: %v", err)
	}
	k.err = errors.New("down")
	if _, err := read(ownerID, orgID, "app", "TOKEN"); !errors.Is(err, ErrKMSUnavailable) {
		t.Fatalf("kms failure: %v", err)
	}
	k.err = nil
	if err := db.Exec("UPDATE public.secrets SET value_ciphertext = ? WHERE id = ?", []byte("tampered ciphertext"), id).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := read(ownerID, orgID, "app", "TOKEN"); !errors.Is(err, errSecretOpen) {
		t.Fatalf("tampered: %v", err)
	}
}
