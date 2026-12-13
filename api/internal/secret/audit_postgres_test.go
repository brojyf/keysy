package secret

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"
)

// queuedEvents returns the payloads in the outbox and empties it.
func queuedEvents(t *testing.T, db *gorm.DB) []map[string]any {
	t.Helper()
	var payloads []string
	if err := db.Raw("DELETE FROM public.outbox WHERE type = 'audit' RETURNING payload::text").Scan(&payloads).Error; err != nil {
		t.Fatal(err)
	}
	events := make([]map[string]any, len(payloads))
	for i, payload := range payloads {
		if err := json.Unmarshal([]byte(payload), &events[i]); err != nil {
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
		queuedEvents(t, db)
	}
	event := func(t *testing.T, details string) map[string]any {
		t.Helper()
		var want map[string]any
		if err := json.Unmarshal([]byte(`{"org_id":"`+orgID+`","action":"secrets_updated","actor_email":"admin@example.com","details":`+details+`}`), &want); err != nil {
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
		}, `{"folder":"production/api","added":["STRIPE_KEY"],"changed":["REDIS_URL","DATABASE_URL"],
			"renamed":[{"from":"API_KEY","to":"OPENAI_API_KEY"},{"from":"DB_URL","to":"REDIS_URL"}],"deleted":["OLD_TOKEN"]}`},
		{"empty lists are left out", []Change{{Key: "OLD_TOKEN", Delete: true}, {Key: "MISSING", Delete: true}},
			`{"folder":"production/api","deleted":["OLD_TOKEN"]}`},
		{"the same value counts as changed", []Change{{Key: "DATABASE_URL", Value: value("old-db")}},
			`{"folder":"production/api","changed":["DATABASE_URL"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start(t)
			if err := save(&fakeKMS{}, "production/api", tc.changes...); err != nil {
				t.Fatal(err)
			}
			got := queuedEvents(t, db)
			if want := []map[string]any{event(t, tc.details)}; !reflect.DeepEqual(got, want) {
				t.Fatalf("events = %v, want %v", got, want)
			}
		})
	}

	t.Run("a save that changes nothing queues nothing", func(t *testing.T) {
		start(t)
		if err := save(&fakeKMS{}, "production/api", Change{Key: "MISSING", Delete: true}); err != nil {
			t.Fatal(err)
		}
		if err := save(&fakeKMS{}, "nowhere", Change{Key: "API_KEY", Delete: true}); err != nil {
			t.Fatal(err)
		}
		if got := queuedEvents(t, db); len(got) != 0 {
			t.Fatalf("events = %v", got)
		}
	})

	t.Run("a failed save queues nothing", func(t *testing.T) {
		start(t)
		if err := save(&fakeKMS{err: errors.New("timeout")}, "production/api", Change{Key: "NEW", Value: value("v")}); !errors.Is(err, ErrKMSUnavailable) {
			t.Fatalf("err = %v", err)
		}
		if got := queuedEvents(t, db); len(got) != 0 {
			t.Fatalf("events = %v", got)
		}
	})

	t.Run("outbox insert failure rolls back the save", func(t *testing.T) {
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
		lockCtx, cancelLock := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelLock()
		blocker := db.WithContext(lockCtx).Begin()
		defer blocker.Rollback()
		if err := blocker.Exec("LOCK TABLE public.outbox IN EXCLUSIVE MODE").Error; err != nil {
			t.Fatal(err)
		}
		var blockerPID int
		if err := blocker.Raw("SELECT pg_backend_pid()").Scan(&blockerPID).Error; err != nil {
			t.Fatal(err)
		}
		saveCtx, cancelSave := context.WithCancel(lockCtx)
		defer cancelSave()
		done := make(chan error, 1)
		go func() {
			done <- (Store{DB: db, KMS: &fakeKMS{}}).Save(saveCtx, "req-1", adminID, orgID, SaveRequest{
				Folder: "production/api", Changes: []Change{
					{Key: "OLD_TOKEN", Delete: true},
					{Key: "API_KEY", NewKey: "OPENAI_API_KEY"},
					{Key: "DATABASE_URL", Value: value("new-db")},
					{Key: "STRIPE_KEY", Value: value("sk")},
				},
			})
		}()
		waitForLockWaiter(t, db.WithContext(lockCtx), blockerPID)
		cancelSave()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("save succeeded, want the outbox insert error")
			}
		case <-lockCtx.Done():
			t.Fatal("save did not return after cancellation")
		}
		if err := blocker.Rollback().Error; err != nil {
			t.Fatal(err)
		}
		if after := secrets(); !reflect.DeepEqual(after, before) {
			t.Fatalf("secrets after save = %v, want %v", after, before)
		}
		if got := queuedEvents(t, db); len(got) != 0 {
			t.Fatalf("events = %v", got)
		}
	})
}

func waitForLockWaiter(t *testing.T, db *gorm.DB, blockerPID int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := db.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'
			AND ? = ANY(pg_blocking_pids(pid))`, blockerPID).Scan(&waiting).Error; err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("save did not wait for the outbox lock")
		}
	}
}
