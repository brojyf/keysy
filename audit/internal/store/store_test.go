package store

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/brojyf/keysy/audit/internal/consumer"
	"github.com/google/uuid"
)

func TestOpenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Open(ctx, "postgres://audit@127.0.0.1:1/audit"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}

func TestInsert(t *testing.T) {
	url := os.Getenv("AUDIT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AUDIT_TEST_DATABASE_URL is not set")
	}
	s, err := Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := s.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	target := "bob@example.com"
	event := consumer.Event{EventID: uuid.New(), OrgID: uuid.New(), OccurredAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Action: "created", ActorEmail: "alice@example.com", Target: &target, Details: json.RawMessage(`{"key":"value"}`)}
	defer s.db.Exec("DELETE FROM audit_events WHERE event_id = ?", event.EventID)
	if inserted, err := s.Insert(context.Background(), event); err != nil || !inserted {
		t.Fatalf("inserted=%v err=%v", inserted, err)
	}
	duplicate := event
	duplicate.Action = "changed"
	if inserted, err := s.Insert(context.Background(), duplicate); err != nil || inserted {
		t.Fatalf("inserted=%v err=%v", inserted, err)
	}
	var count int64
	if err := s.db.Table("audit_events").Where("event_id = ?", event.EventID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	var row struct {
		EventID    uuid.UUID
		OrgID      uuid.UUID
		OccurredAt time.Time
		Action     string
		ActorEmail string
		Target     *string
		Details    []byte
	}
	if err := s.db.Raw("SELECT event_id, org_id, occurred_at, action, actor_email, target, details FROM audit_events WHERE event_id = ?", event.EventID).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(row.Details, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(event.Details, &want); err != nil {
		t.Fatal(err)
	}
	if row.EventID != event.EventID || row.OrgID != event.OrgID || !row.OccurredAt.Equal(event.OccurredAt) || row.Action != event.Action || row.ActorEmail != event.ActorEmail || row.Target == nil || *row.Target != target || !reflect.DeepEqual(got, want) {
		t.Fatalf("row=%+v details=%s", row, row.Details)
	}
	withoutTarget := consumer.Event{EventID: uuid.New(), OrgID: event.OrgID, OccurredAt: event.OccurredAt, Action: "created", ActorEmail: "alice@example.com", Details: json.RawMessage(`{}`)}
	defer s.db.Exec("DELETE FROM audit_events WHERE event_id = ?", withoutTarget.EventID)
	if inserted, err := s.Insert(context.Background(), withoutTarget); err != nil || !inserted {
		t.Fatalf("inserted=%v err=%v", inserted, err)
	}
	var nullTargets int64
	if err := s.db.Table("audit_events").Where("event_id = ? AND target IS NULL", withoutTarget.EventID).Count(&nullTargets).Error; err != nil || nullTargets != 1 {
		t.Fatalf("null targets=%d err=%v", nullTargets, err)
	}
}

func TestDeleteOrg(t *testing.T) {
	url := os.Getenv("AUDIT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("AUDIT_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := s.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	deletedOrg, otherOrg := uuid.New(), uuid.New()
	defer s.db.Exec("DELETE FROM deleted_orgs WHERE org_id = ?", deletedOrg)
	defer s.db.Exec("DELETE FROM audit_events WHERE org_id IN (?, ?)", deletedOrg, otherOrg)
	event := consumer.Event{EventID: uuid.New(), OrgID: deletedOrg, OccurredAt: time.Now(), Action: "created", ActorEmail: "alice@example.com", Details: json.RawMessage(`{}`)}
	other := event
	other.EventID = uuid.New()
	other.OrgID = otherOrg
	for _, e := range []consumer.Event{event, other} {
		if inserted, err := s.Insert(ctx, e); err != nil || !inserted {
			t.Fatalf("inserted=%v err=%v", inserted, err)
		}
	}
	for range 2 {
		if err := s.DeleteOrg(ctx, deletedOrg); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := s.db.Table("deleted_orgs").Where("org_id = ?", deletedOrg).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("tombstones=%d err=%v", count, err)
	}
	for _, tc := range []struct {
		id   uuid.UUID
		want int64
	}{{deletedOrg, 0}, {otherOrg, 1}} {
		if err := s.db.Table("audit_events").Where("org_id = ?", tc.id).Count(&count).Error; err != nil || count != tc.want {
			t.Fatalf("org=%s count=%d err=%v", tc.id, count, err)
		}
	}
	event.EventID = uuid.New()
	if inserted, err := s.Insert(ctx, event); err != nil || inserted {
		t.Fatalf("inserted=%v err=%v", inserted, err)
	}
	if err := s.db.Table("audit_events").Where("org_id = ?", deletedOrg).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}
