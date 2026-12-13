package secret

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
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
		{ownerID, orgID, "production/api", []Change{{Key: "Z_KEY", Value: value("z")}, {Key: "A_KEY", Value: value("a")}}},
		{ownerID, orgID, "app", []Change{{Key: "TOKEN", Value: value("t")}}},
		{ownerID, orgID, "old", []Change{{Key: "GONE", Value: value("g")}}},
		{ownerID, orgID, "old", []Change{{Key: "GONE", Delete: true}}},
		{otherID, secondOrgID, "elsewhere", []Change{{Key: "OTHER", Value: value("o")}}},
	} {
		if err := store.Save(ctx, "req-1", step.caller, step.org, SaveRequest{Folder: step.folder, Changes: step.changes}); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("owner and admin list non-empty folders of their org in order", func(t *testing.T) {
		want := []Folder{{Folder: "app", Keys: []string{"TOKEN"}}, {Folder: "production/api", Keys: []string{"A_KEY", "Z_KEY"}}}
		for _, caller := range []string{ownerID, adminID} {
			got, err := store.List(ctx, caller, orgID)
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
}
