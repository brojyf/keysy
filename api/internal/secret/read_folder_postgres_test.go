package secret

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/kms"
)

// limitedKMS rejects a request over the kms batch limit, as kms does.
type limitedKMS struct{ *fakeKMS }

func (k limitedKMS) Unwrap(ctx context.Context, requestID string, items []kms.UnwrapItem) ([][]byte, error) {
	if len(items) > MaxChanges {
		return nil, errors.New("too many items")
	}
	return k.fakeKMS.Unwrap(ctx, requestID, items)
}

func TestStoreReadFolderPostgres(t *testing.T) {
	db := openSeeded(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	k := &fakeKMS{t: t}
	store := Store{DB: db, KMS: limitedKMS{k}}
	save := func(folder string, changes ...Change) {
		t.Helper()
		if err := store.Save(ctx, "req", ownerID, orgID, SaveRequest{Folder: folder, Changes: changes}); err != nil {
			t.Fatal(err)
		}
	}
	clearEvents := func() {
		t.Helper()
		if err := db.Exec("DELETE FROM public.audit_events").Error; err != nil {
			t.Fatal(err)
		}
	}
	save("app/prod", Change{Key: "TOKEN", Value: value("secret")}, Change{Key: "EMPTY", Value: value("")})
	save("app/dev", Change{Key: "TOKEN", Value: value("dev")})
	clearEvents()

	got, err := store.ReadFolder(ctx, "req", adminID, orgID, "app/prod")
	if err != nil || !reflect.DeepEqual(got, map[string]string{"TOKEN": "secret", "EMPTY": ""}) {
		t.Fatalf("values = %v, %v", got, err)
	}
	want := []map[string]any{{"org_id": orgID, "action": "secrets_read", "actor_email": "admin@example.com", "target": "app/prod", "details": map[string]any{}}}
	if events := auditEvents(t, db); !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %v", events)
	}
	clearEvents()

	for _, tc := range []struct {
		name, caller, folder string
		kmsErr, want         error
	}{
		{"developer", devID, "app/prod", nil, ErrForbidden},
		{"non-member", otherID, "app/prod", nil, ErrOrgNotFound},
		{"deleted account", deletedID, "app/prod", nil, ErrOrgNotFound},
		{"missing folder", ownerID, "missing", nil, ErrFolderNotFound},
		{"parent folder", ownerID, "app", nil, ErrFolderNotFound},
		{"open failed", ownerID, "app/prod", kms.ErrOpenFailed, errSecretOpen},
		{"kms down", ownerID, "app/prod", errors.New("down"), ErrKMSUnavailable},
	} {
		k.err = tc.kmsErr
		if values, err := store.ReadFolder(ctx, "req", tc.caller, orgID, tc.folder); !errors.Is(err, tc.want) || values != nil {
			t.Fatalf("%s: %v, %v", tc.name, values, err)
		}
	}
	k.err = nil
	if events := auditEvents(t, db); len(events) != 0 {
		t.Fatalf("failed reads wrote events: %v", events)
	}

	// More secrets than one kms request can hold.
	var changes []Change
	for i := range MaxChanges {
		changes = append(changes, Change{Key: fmt.Sprintf("KEY_%d", i), Value: value(fmt.Sprint(i))})
	}
	save("app/prod", changes...)
	got, err = store.ReadFolder(ctx, "req", ownerID, orgID, "app/prod")
	if err != nil || len(got) != MaxChanges+2 || got["KEY_999"] != "999" || got["TOKEN"] != "secret" {
		t.Fatalf("large folder: %d values, %v", len(got), err)
	}

	// One damaged secret fails the whole read.
	if err := db.Exec("UPDATE public.secrets SET value_ciphertext = 'damaged ciphertext' WHERE key = 'KEY_5'").Error; err != nil {
		t.Fatal(err)
	}
	if values, err := store.ReadFolder(ctx, "req", ownerID, orgID, "app/prod"); !errors.Is(err, errSecretOpen) || values != nil {
		t.Fatalf("damaged secret: %d values, %v", len(values), err)
	}

	// No audit event, no values.
	if err := db.Exec("ALTER TABLE public.audit_events RENAME TO audit_events_hidden").Error; err != nil {
		t.Fatal(err)
	}
	values, readErr := store.ReadFolder(ctx, "req", ownerID, orgID, "app/dev")
	if err := db.Exec("ALTER TABLE public.audit_events_hidden RENAME TO audit_events").Error; err != nil {
		t.Fatal(err)
	}
	if readErr == nil || values != nil {
		t.Fatalf("read without audit event: %d values, %v", len(values), readErr)
	}
}
