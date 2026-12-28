package secret

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestStoreMetadataPostgres(t *testing.T) {
	db := openSeeded(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	kms := &fakeKMS{}
	store := Store{DB: db, KMS: kms}
	save := func(changes ...Change) error {
		return store.Save(ctx, "req-1", ownerID, orgID, SaveRequest{Folder: "app", Changes: changes})
	}
	details := func(want map[string]Detail) {
		t.Helper()
		got, err := store.List(ctx, ownerID, orgID)
		if err != nil || len(got) != 1 || !reflect.DeepEqual(got[0].Details, want) {
			t.Fatalf("folders = %#v, err = %v, want details %#v", got, err, want)
		}
	}

	if err := save(Change{Key: "A", Value: value("a"), Note: value("first"), ExpiresOn: value("2027-01-02")}, Change{Key: "B", Value: value("b")}); err != nil {
		t.Fatal(err)
	}
	details(map[string]Detail{"A": {Note: "first", ExpiresOn: "2027-01-02"}})

	calls := kms.calls
	if err := save(Change{Key: "A", ExpiresOn: value("")}, Change{Key: "B", Note: value("second")}); err != nil {
		t.Fatal(err)
	}
	details(map[string]Detail{"A": {Note: "first"}, "B": {Note: "second"}})
	if kms.calls != calls {
		t.Fatal("a note or date change must not call kms")
	}
	var event string
	if err := db.Raw("SELECT details->>'changed' FROM public.audit_events ORDER BY occurred_at DESC LIMIT 1").Scan(&event).Error; err != nil || event != `["A", "B"]` {
		t.Fatalf("changed = %s, err = %v", event, err)
	}

	if err := save(Change{Key: "A", NewKey: "C"}); err != nil {
		t.Fatal(err)
	}
	details(map[string]Detail{"C": {Note: "first"}, "B": {Note: "second"}})

	if err := save(Change{Key: "MISSING", Note: value("x")}); !errors.Is(err, ErrSecretNotFound) {
		t.Fatalf("err = %v, want %v", err, ErrSecretNotFound)
	}
	if err := save(Change{Key: "B", Note: value("")}, Change{Key: "C", Note: value("")}); err != nil {
		t.Fatal(err)
	}
	details(nil)
}
