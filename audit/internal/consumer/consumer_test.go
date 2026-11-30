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
}

func (s *fakeStore) Insert(_ context.Context, event Event) error {
	s.calls = append(s.calls, event)
	if s.signal != nil {
		s.signal <- struct{}{}
	}
	i := len(s.calls) - 1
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
func (s *stuckStore) Insert(ctx context.Context, _ Event) error {
	s.calls++
	if s.calls == 1 {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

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
