package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBackfillAuditEventTargets(t *testing.T) {
	url := os.Getenv("AUDIT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AUDIT_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	db, err := s.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	member := "member@example.com"
	folder := "/production"
	newTarget := "new@example.com"
	tests := []struct {
		action, actor, details, wantActor, wantDetails string
		target, wantTarget                             *string
	}{
		{"member_removed", "admin@example.com", `{"member_email":"member@example.com","keep":1}`, "admin@example.com", `{"keep":1}`, nil, &member},
		{"member_role_changed", "admin@example.com", `{"member_email":"member@example.com","keep":1}`, "admin@example.com", `{"keep":1}`, nil, &member},
		{"owner_transferred", "admin@example.com", `{"member_email":"member@example.com","keep":1}`, "admin@example.com", `{"keep":1}`, nil, &member},
		{"member_joined", member, `{"invited_by_email":"admin@example.com","keep":1}`, "admin@example.com", `{"keep":1}`, nil, &member},
		{"secrets_updated", "admin@example.com", `{"folder":"/production","keep":1}`, "admin@example.com", `{"keep":1}`, nil, &folder},
		{"member_left", member, `{"member_email":"member@example.com","invited_by_email":"admin@example.com","folder":"/production"}`, member, `{"member_email":"member@example.com","invited_by_email":"admin@example.com","folder":"/production"}`, nil, nil},
		{"member_removed", "admin@example.com", `{"keep":1}`, "admin@example.com", `{"keep":1}`, &newTarget, &newTarget},
		{"member_removed", "admin@example.com", `{"member_email":"member@example.com"}`, "admin@example.com", `{"member_email":"member@example.com"}`, &newTarget, &newTarget},
		{"member_removed", "admin@example.com", `{"keep":1}`, "admin@example.com", `{"keep":1}`, nil, nil},
		{"other_action", "admin@example.com", `{"member_email":"member@example.com","invited_by_email":"admin@example.com","folder":"/production"}`, "admin@example.com", `{"member_email":"member@example.com","invited_by_email":"admin@example.com","folder":"/production"}`, nil, nil},
	}
	org := uuid.New()
	ids := make([]uuid.UUID, len(tests))
	for i, tc := range tests {
		ids[i] = uuid.New()
		_, err := tx.ExecContext(ctx, `INSERT INTO audit_events (event_id, org_id, occurred_at, action, actor_email, target, details) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)`, ids[i], org, time.Now(), tc.action, tc.actor, tc.target, tc.details)
		if err != nil {
			t.Fatal(err)
		}
	}

	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	migration, err := os.ReadFile(filepath.Join(filepath.Dir(testFile), "..", "..", "migrations", "00006_backfill_audit_event_targets.sql"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(migration), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "-- +goose") {
			lines = append(lines, line)
		}
	}
	for run := 1; run <= 2; run++ {
		for _, statement := range strings.Split(strings.Join(lines, "\n"), ";") {
			if strings.TrimSpace(statement) == "" {
				continue
			}
			result, err := tx.ExecContext(ctx, statement)
			if err != nil {
				t.Fatalf("run %d: %v", run, err)
			}
			if run == 2 {
				count, err := result.RowsAffected()
				if err != nil || count != 0 {
					t.Fatalf("second run affected %d rows: %v", count, err)
				}
			}
		}
		for i, tc := range tests {
			var action, actor string
			var target *string
			var details []byte
			if err := tx.QueryRowContext(ctx, `SELECT action, actor_email, target, details FROM audit_events WHERE event_id = $1`, ids[i]).Scan(&action, &actor, &target, &details); err != nil {
				t.Fatal(err)
			}
			var gotDetails, wantDetails any
			if err := json.Unmarshal(details, &gotDetails); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.wantDetails), &wantDetails); err != nil {
				t.Fatal(err)
			}
			if action != tc.action || actor != tc.wantActor || !reflect.DeepEqual(target, tc.wantTarget) || !reflect.DeepEqual(gotDetails, wantDetails) {
				t.Errorf("run %d row %d: action=%q actor=%q target=%v details=%s; want action=%q actor=%q target=%v details=%s", run, i, action, actor, target, details, tc.action, tc.wantActor, tc.wantTarget, tc.wantDetails)
			}
		}
	}
}
