package secret

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func auditEvents(t *testing.T, db *gorm.DB) []map[string]any {
	t.Helper()
	var rows []string
	if err := db.Raw(`SELECT (to_jsonb(audit_events) - 'id' - 'occurred_at')::text FROM public.audit_events`).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	events := make([]map[string]any, len(rows))
	for i, row := range rows {
		if err := json.Unmarshal([]byte(row), &events[i]); err != nil {
			t.Fatal(err)
		}
	}
	return events
}

func TestStoreSaveAuditPostgres(t *testing.T) {
	db := openSeeded(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	save := func(k *fakeKMS, folder string, changes ...Change) error {
		return Store{DB: db, KMS: k}.Save(ctx, "req-1", adminID, orgID, SaveRequest{Folder: folder, Changes: changes})
	}
	// start saves the folder's first secrets and drops their events.
	start := func(t *testing.T) {
		t.Helper()
		if err := db.Exec("DELETE FROM public.folders").Error; err != nil {
			t.Fatal(err)
		}
		if err := save(&fakeKMS{}, "production/api",
			Change{Key: "DATABASE_URL", Value: value("old-db")}, Change{Key: "API_KEY", Value: value("old-api")},
			Change{Key: "DB_URL", Value: value("old-url")}, Change{Key: "OLD_TOKEN", Value: value("old-token")}); err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("DELETE FROM public.audit_events").Error; err != nil {
			t.Fatal(err)
		}
	}
	event := func(t *testing.T, details string) map[string]any {
		t.Helper()
		var want map[string]any
		if err := json.Unmarshal([]byte(`{"org_id":"`+orgID+`","action":"secrets_updated","actor_email":"admin@example.com","target":"production/api","details":`+details+`}`), &want); err != nil {
			t.Fatal(err)
		}
		return want
	}

	for _, tc := range []struct {
		name    string
		changes []Change
		details string
	}{
		{"one event for the whole save, without values", []Change{
			{Key: "OLD_TOKEN", Delete: true},
			{Key: "API_KEY", NewKey: "OPENAI_API_KEY"},
			{Key: "DB_URL", NewKey: "REDIS_URL", Value: value("new-url")},
			{Key: "DATABASE_URL", Value: value("new-db")},
			{Key: "STRIPE_KEY", Value: value("sk")},
		}, `{"added":["STRIPE_KEY"],"changed":["REDIS_URL","DATABASE_URL"],
			"renamed":[{"from":"API_KEY","to":"OPENAI_API_KEY"},{"from":"DB_URL","to":"REDIS_URL"}],"deleted":["OLD_TOKEN"]}`},
		{"empty lists are left out", []Change{{Key: "OLD_TOKEN", Delete: true}, {Key: "MISSING", Delete: true}},
			`{"deleted":["OLD_TOKEN"]}`},
		{"the same value counts as changed", []Change{{Key: "DATABASE_URL", Value: value("old-db")}},
			`{"changed":["DATABASE_URL"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start(t)
			if err := save(&fakeKMS{}, "production/api", tc.changes...); err != nil {
				t.Fatal(err)
			}
			got := auditEvents(t, db)
			if want := []map[string]any{event(t, tc.details)}; !reflect.DeepEqual(got, want) {
				t.Fatalf("events = %v, want %v", got, want)
			}
		})
	}

	t.Run("a save that changes nothing writes no event", func(t *testing.T) {
		start(t)
		if err := save(&fakeKMS{}, "production/api", Change{Key: "MISSING", Delete: true}); err != nil {
			t.Fatal(err)
		}
		if err := save(&fakeKMS{}, "nowhere", Change{Key: "API_KEY", Delete: true}); err != nil {
			t.Fatal(err)
		}
		if got := auditEvents(t, db); len(got) != 0 {
			t.Fatalf("events = %v", got)
		}
	})

	t.Run("a failed save writes no event", func(t *testing.T) {
		start(t)
		if err := save(&fakeKMS{err: errors.New("timeout")}, "production/api", Change{Key: "NEW", Value: value("v")}); !errors.Is(err, ErrKMSUnavailable) {
			t.Fatalf("err = %v", err)
		}
		if got := auditEvents(t, db); len(got) != 0 {
			t.Fatalf("events = %v", got)
		}
	})

	t.Run("audit insert failure rolls back the save", func(t *testing.T) {
		start(t)
		type secretRow struct {
			ID, Folder, Key        string
			Ciphertext, WrappedDEK []byte
		}
		secrets := func() []secretRow {
			t.Helper()
			var rows []secretRow
			if err := db.Raw(`SELECT secrets.id, folders.path AS folder, secrets.key,
				secrets.value_ciphertext AS ciphertext, secrets.wrapped_dek
				FROM public.secrets JOIN public.folders ON folders.id = secrets.folder_id
				ORDER BY folders.path, secrets.key`).Scan(&rows).Error; err != nil {
				t.Fatal(err)
			}
			return rows
		}
		before := secrets()
		if err := db.Exec("ALTER TABLE public.audit_events ADD CONSTRAINT reject_test_events CHECK (false) NOT VALID").Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Exec("ALTER TABLE public.audit_events DROP CONSTRAINT reject_test_events").Error; err != nil {
				t.Error(err)
			}
		})
		err := (Store{DB: db, KMS: &fakeKMS{}}).Save(ctx, "req-1", adminID, orgID, SaveRequest{
			Folder: "production/api", Changes: []Change{
				{Key: "OLD_TOKEN", Delete: true},
				{Key: "API_KEY", NewKey: "OPENAI_API_KEY"},
				{Key: "DATABASE_URL", Value: value("new-db")},
				{Key: "STRIPE_KEY", Value: value("sk")},
			},
		})
		if err == nil || !strings.Contains(err.Error(), "reject_test_events") {
			t.Fatalf("save error = %v, want reject_test_events constraint violation", err)
		}
		if after := secrets(); !reflect.DeepEqual(after, before) {
			t.Fatalf("secrets after save = %v, want %v", after, before)
		}
		if got := auditEvents(t, db); len(got) != 0 {
			t.Fatalf("events = %v", got)
		}
	})
}
