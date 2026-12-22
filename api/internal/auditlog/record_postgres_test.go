package auditlog_test

import (
	"errors"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/auditlog"
	"github.com/brojyf/keysy/api/internal/pgtest"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestRecordPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const orgID = "20000000-0000-0000-0000-000000000001"
	const actor = "actor@example.com"
	if err := db.Exec("INSERT INTO public.orgs (id, name) VALUES (?, 'Org')", orgID).Error; err != nil {
		t.Fatal(err)
	}

	if err := db.Transaction(func(tx *gorm.DB) error {
		for _, event := range []auditlog.Event{
			{OrgID: orgID, Action: "member_left", ActorEmail: actor, Details: map[string]string(nil)},
			{OrgID: orgID, Action: "owner_transferred", ActorEmail: actor, Target: "owner@example.com"},
			{OrgID: orgID, Action: "member_joined", ActorEmail: actor, Target: "joiner@example.com", Details: map[string]string{"role": "admin"}},
		} {
			if err := auditlog.Record(tx, event); err != nil {
				return err
			}
		}
		if err := auditlog.Record(tx, auditlog.Event{OrgID: orgID, Action: "invalid", ActorEmail: actor, Details: []string{}}); err == nil {
			return errors.New("record accepted non-object details")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	rollback := errors.New("roll back the event")
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := auditlog.Record(tx, auditlog.Event{OrgID: orgID, Action: "member_removed", ActorEmail: actor}); err != nil {
			return err
		}
		return rollback
	}); !errors.Is(err, rollback) {
		t.Fatalf("rollback error=%v", err)
	}

	var events []struct {
		ID, OrgID, Action, ActorEmail, Details string
		OccurredAt                             time.Time
		Target                                 *string
	}
	if err := db.Raw(`SELECT id, org_id, occurred_at, action, actor_email, target, details::text
		FROM public.audit_events ORDER BY action`).Scan(&events).Error; err != nil {
		t.Fatal(err)
	}
	want := []struct{ action, target, details string }{
		{"member_joined", "joiner@example.com", `{"role": "admin"}`},
		{"member_left", "", "{}"},
		{"owner_transferred", "owner@example.com", "{}"},
	}
	if len(events) != len(want) {
		t.Fatalf("events=%v, want %d rows", events, len(want))
	}
	for i, event := range events {
		expected := want[i]
		if id, err := uuid.Parse(event.ID); err != nil || id == uuid.Nil || event.OccurredAt.IsZero() {
			t.Fatalf("event %q has id=%q and occurred_at=%v", event.Action, event.ID, event.OccurredAt)
		}
		if event.OrgID != orgID || event.Action != expected.action || event.ActorEmail != actor || event.Details != expected.details {
			t.Fatalf("event=%+v, want org=%s action=%s actor=%s details=%s", event, orgID, expected.action, actor, expected.details)
		}
		if expected.target == "" {
			if event.Target != nil {
				t.Fatalf("event %q target=%q, want NULL", event.Action, *event.Target)
			}
		} else if event.Target == nil || *event.Target != expected.target {
			t.Fatalf("event %q target=%v, want %q", event.Action, event.Target, expected.target)
		}
	}
}
