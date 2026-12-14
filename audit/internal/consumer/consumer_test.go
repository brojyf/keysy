package consumer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
)

const eventID = "48c8a56b-ae19-4bc2-bf18-57b037069e06"
const orgID = "f58597f4-1c01-4717-abd0-d796ecaf8d1b"
const email = "alice@example.com"
const payload = `{"org_id":"` + orgID + `","action":"created","actor_email":"` + email + `","details":{"key":"value"}}`

type fakeStore struct {
	calls    []Event
	failures []error
	signal   chan struct{}
	deleted  []uuid.UUID
	skipped  bool
}

func (s *fakeStore) Insert(_ context.Context, event Event) (bool, error) {
	s.calls = append(s.calls, event)
	if s.signal != nil {
		s.signal <- struct{}{}
	}
	i := len(s.calls) - 1
	if i < len(s.failures) {
		return false, s.failures[i]
	}
	return !s.skipped, nil
}

func (s *fakeStore) DeleteOrg(_ context.Context, id uuid.UUID) error {
	s.deleted = append(s.deleted, id)
	i := len(s.deleted) - 1
	if i < len(s.failures) {
		return s.failures[i]
	}
	return nil
}
func TestHandle(t *testing.T) {
	tests := []struct {
		name, id, value, want string
		failures              []error
		calls                 int
	}{
		{"success", eventID, payload, "audit event stored", nil, 1},
		{"missing id", "", payload, "missing_event_id", nil, 0},
		{"invalid id", "invalid", payload, "missing_event_id", nil, 0},
		{"email id", email, payload, "missing_event_id", nil, 0},
		{"invalid json", eventID, "{", "invalid_payload", nil, 0},
		{"invalid org", eventID, strings.Replace(payload, orgID, "bad", 1), "invalid_payload", nil, 0},
		{"empty action", eventID, strings.Replace(payload, "created", "", 1), "invalid_payload", nil, 0},
		{"empty actor", eventID, strings.Replace(payload, email, "", 1), "invalid_payload", nil, 0},
		{"missing details", eventID, `{"org_id":"` + orgID + `","action":"created","actor_email":"` + email + `"}`, "invalid_payload", nil, 0},
		{"null details", eventID, strings.Replace(payload, `{"key":"value"}`, "null", 1), "invalid_payload", nil, 0},
		{"array details", eventID, strings.Replace(payload, `{"key":"value"}`, "[]", 1), "invalid_payload", nil, 0},
		{"scalar details", eventID, strings.Replace(payload, `{"key":"value"}`, "1", 1), "invalid_payload", nil, 0},
		{"retry", eventID, payload, "audit event stored", []error{errors.New("unavailable"), errors.New("unavailable")}, 3},
	}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			store := &fakeStore{failures: tc.failures}
			c := Consumer{Store: store, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Backoff: []time.Duration{time.Microsecond}, InsertTimeout: time.Second}
			r := &kgo.Record{Timestamp: now, Value: []byte(tc.value)}
			if tc.id != "" {
				r.Headers = []kgo.RecordHeader{{Key: "id", Value: []byte(tc.id)}}
			}
			if !c.handle(context.Background(), r) || len(store.calls) != tc.calls || !strings.Contains(logs.String(), tc.want) || strings.Contains(logs.String(), email) {
				t.Fatalf("calls=%d logs=%s", len(store.calls), logs.String())
			}
			want := Event{EventID: uuid.MustParse(eventID), OrgID: uuid.MustParse(orgID), OccurredAt: now, Action: "created", ActorEmail: email, Details: json.RawMessage(`{"key":"value"}`)}
			for _, got := range store.calls {
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("event=%+v", got)
				}
			}
		})
	}
}
func TestHandleTarget(t *testing.T) {
	withTarget := func(target string) string {
		return `{"org_id":"` + orgID + `","action":"created","actor_email":"` + email + `","target":` + target + `,"details":{"key":"value"}}`
	}
	valid := "bob@example.com"
	for _, tc := range []struct {
		name, value string
		want        *string
		stored      bool
	}{
		{"missing target is stored as null", payload, nil, true},
		{"null target is stored as null", withTarget("null"), nil, true},
		{"valid target", withTarget(`"` + valid + `"`), &valid, true},
		{"empty target", withTarget(`""`), nil, false},
		{"number target", withTarget("1"), nil, false},
		{"object target", withTarget("{}"), nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			store := &fakeStore{}
			c := Consumer{Store: store, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Backoff: []time.Duration{time.Microsecond}, InsertTimeout: time.Second}
			r := &kgo.Record{Headers: []kgo.RecordHeader{{Key: "id", Value: []byte(eventID)}}, Value: []byte(tc.value)}
			if !c.handle(context.Background(), r) {
				t.Fatalf("handle stopped: %s", logs.String())
			}
			if !tc.stored {
				if len(store.calls) != 0 || !strings.Contains(logs.String(), "invalid_payload") {
					t.Fatalf("calls=%d logs=%s", len(store.calls), logs.String())
				}
				return
			}
			if len(store.calls) != 1 || !reflect.DeepEqual(store.calls[0].Target, tc.want) {
				t.Fatalf("calls=%+v", store.calls)
			}
		})
	}
}
func TestCancelBackoff(t *testing.T) {
	var logs bytes.Buffer
	signal := make(chan struct{}, 1)
	store := &fakeStore{failures: []error{errors.New("unavailable")}, signal: signal}
	c := Consumer{Store: store, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Backoff: []time.Duration{time.Hour}, InsertTimeout: time.Second}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	go func() {
		done <- c.handle(ctx, &kgo.Record{Headers: []kgo.RecordHeader{{Key: "id", Value: []byte(eventID)}}, Value: []byte(payload)})
	}()
	<-signal
	cancel()
	if <-done || strings.Contains(logs.String(), "audit event dropped") || strings.Contains(logs.String(), email) {
		t.Fatalf("logs=%s", logs.String())
	}
}

type stuckStore struct{ calls int }

// Insert blocks on the first call until its context ends, like a locked row or a dead connection.
func (s *stuckStore) Insert(ctx context.Context, _ Event) (bool, error) {
	s.calls++
	if s.calls == 1 {
		<-ctx.Done()
		return false, ctx.Err()
	}
	return true, nil
}

func (s *stuckStore) DeleteOrg(context.Context, uuid.UUID) error { return nil }

func TestInsertTimeout(t *testing.T) {
	var logs bytes.Buffer
	store := &stuckStore{}
	c := Consumer{Store: store, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Backoff: []time.Duration{time.Microsecond}, InsertTimeout: 10 * time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if !c.handle(ctx, &kgo.Record{Headers: []kgo.RecordHeader{{Key: "id", Value: []byte(eventID)}}, Value: []byte(payload)}) || store.calls != 2 || !strings.Contains(logs.String(), "audit insert failed") {
		t.Fatalf("calls=%d logs=%s", store.calls, logs.String())
	}
}

func TestHandleDeleteAndSkip(t *testing.T) {
	tests := []struct {
		name, value, want string
		failures          []error
		skipped           bool
		inserts, deletes  int
	}{
		{"delete", `{"org_id":"` + orgID + `","action":"org_deleted"}`, "audit org events deleted", nil, false, 0, 1},
		{"invalid org", `{"org_id":"bad","action":"org_deleted"}`, "invalid_payload", nil, false, 0, 0},
		{"delete retry", `{"org_id":"` + orgID + `","action":"org_deleted"}`, "audit org events deleted", []error{errors.New("unavailable"), errors.New("unavailable")}, false, 0, 3},
		{"skip", payload, "audit event skipped", nil, true, 1, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			store := &fakeStore{failures: tc.failures, skipped: tc.skipped}
			c := Consumer{Store: store, Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Backoff: []time.Duration{time.Microsecond}, InsertTimeout: time.Second}
			r := &kgo.Record{Headers: []kgo.RecordHeader{{Key: "id", Value: []byte(eventID)}}, Value: []byte(tc.value)}
			if !c.handle(context.Background(), r) || len(store.calls) != tc.inserts || len(store.deleted) != tc.deletes || !strings.Contains(logs.String(), tc.want) || strings.Contains(logs.String(), email) {
				t.Fatalf("inserts=%d deletes=%v logs=%s", len(store.calls), store.deleted, logs.String())
			}
			if tc.skipped && strings.Contains(logs.String(), "audit event dropped") {
				t.Fatalf("logs=%s", logs.String())
			}
			for _, id := range store.deleted {
				if id != uuid.MustParse(orgID) {
					t.Fatalf("deleted org=%s", id)
				}
			}
		})
	}
}
