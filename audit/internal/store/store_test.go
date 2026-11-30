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
	event := consumer.Event{EventID: uuid.New(), OrgID: uuid.New(), OccurredAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Action: "created", ActorEmail: "alice@example.com", Details: json.RawMessage(`{"key":"value"}`)}
	defer s.db.Exec("DELETE FROM audit_events WHERE event_id = ?", event.EventID)
	if err := s.Insert(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	duplicate := event
	duplicate.Action = "changed"
	if err := s.Insert(context.Background(), duplicate); err != nil {
		t.Fatal(err)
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
		Details    []byte
	}
	if err := s.db.Raw("SELECT event_id, org_id, occurred_at, action, actor_email, details FROM audit_events WHERE event_id = ?", event.EventID).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(row.Details, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(event.Details, &want); err != nil {
		t.Fatal(err)
	}
	if row.EventID != event.EventID || row.OrgID != event.OrgID || !row.OccurredAt.Equal(event.OccurredAt) || row.Action != event.Action || row.ActorEmail != event.ActorEmail || !reflect.DeepEqual(got, want) {
		t.Fatalf("row=%+v details=%s", row, row.Details)
	}
}
