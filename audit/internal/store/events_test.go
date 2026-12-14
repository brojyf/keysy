package store

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/brojyf/keysy/audit/internal/consumer"
	"github.com/google/uuid"
)

func TestEscapeLike(t *testing.T) {
	for _, tc := range []struct{ input, want string }{{`a%b_c\d`, `a\%b\_c\\d`}, {"normal", "normal"}} {
		if got := escapeLike(tc.input); got != tc.want {
			t.Fatalf("escapeLike(%q)=%q want %q", tc.input, got, tc.want)
		}
	}
}

func TestListEventsIntegration(t *testing.T) {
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
	org, other := uuid.New(), uuid.New()
	defer s.db.Exec("DELETE FROM audit_events WHERE org_id IN (?, ?)", org, other)
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	memberTarget := "Member_@example.com"
	events := []consumer.Event{
		{EventID: uuid.MustParse("00000000-0000-0000-0000-000000000001"), OrgID: org, OccurredAt: at, Action: "member_joined", ActorEmail: "Alice%_@example.com", Target: &memberTarget, Details: json.RawMessage(`{"member_email":"decoy@example.com"}`)},
		{EventID: uuid.MustParse("00000000-0000-0000-0000-000000000002"), OrgID: org, OccurredAt: at, Action: "member_left", ActorEmail: "bob@example.com", Details: json.RawMessage(`{"invited_by_email":"decoy@example.com"}`)},
		{EventID: uuid.MustParse("00000000-0000-0000-0000-000000000003"), OrgID: org, OccurredAt: at.Add(time.Hour), Action: "member_removed", ActorEmail: "carol@example.com", Details: json.RawMessage(`{}`)},
	}
	// Use random IDs while preserving a known tie-break order.
	ids := []uuid.UUID{uuid.New(), uuid.New()}
	if bytes.Compare(ids[0][:], ids[1][:]) > 0 {
		ids[0], ids[1] = ids[1], ids[0]
	}
	events[0].EventID = ids[0]
	events[1].EventID = ids[1]
	events[2].EventID = uuid.New()
	for _, e := range events {
		if inserted, err := s.Insert(ctx, e); err != nil || !inserted {
			t.Fatalf("inserted=%v err=%v", inserted, err)
		}
	}
	outsider := events[0]
	outsider.EventID = uuid.New()
	outsider.OrgID = other
	if _, err := s.Insert(ctx, outsider); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		filters Filters
		ids     []uuid.UUID
	}{
		{"ordering and organization", Filters{}, []uuid.UUID{events[2].EventID, events[1].EventID, events[0].EventID}},
		{"actor case insensitive", Filters{Actor: "ALICE"}, []uuid.UUID{events[0].EventID}},
		{"actor percent literal", Filters{Actor: "%"}, []uuid.UUID{events[0].EventID}},
		{"actor underscore literal", Filters{Actor: "_"}, []uuid.UUID{events[0].EventID}},
		{"q actor", Filters{Query: "CAROL"}, []uuid.UUID{events[2].EventID}},
		{"q target", Filters{Query: "MEMBER_@"}, []uuid.UUID{events[0].EventID}},
		{"q ignores details", Filters{Query: "DECOY@"}, []uuid.UUID{}},
		{"q percent literal", Filters{Query: "%"}, []uuid.UUID{events[0].EventID}},
		{"q underscore literal", Filters{Query: "_"}, []uuid.UUID{events[0].EventID}},
		{"action", Filters{Action: "member_left"}, []uuid.UUID{events[1].EventID}},
		{"from inclusive", Filters{From: &at}, []uuid.UUID{events[2].EventID, events[1].EventID, events[0].EventID}},
		{"to exclusive", Filters{To: &at}, []uuid.UUID{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.filters.OrgID = org
			page, err := s.ListEvents(ctx, tc.filters)
			if err != nil {
				t.Fatal(err)
			}
			got := []uuid.UUID{}
			for _, e := range page.Events {
				got = append(got, e.EventID)
			}
			if !reflect.DeepEqual(got, tc.ids) || page.Total != int64(len(tc.ids)) {
				t.Fatalf("ids=%v total=%d want=%v", got, page.Total, tc.ids)
			}
		})
	}
	withTarget, err := s.ListEvents(ctx, Filters{OrgID: org, Query: "MEMBER_@"})
	if err != nil || len(withTarget.Events) != 1 || withTarget.Events[0].Target == nil || *withTarget.Events[0].Target != memberTarget {
		t.Fatalf("target of the matching event: %+v err=%v", withTarget.Events, err)
	}
	withoutTarget, err := s.ListEvents(ctx, Filters{OrgID: org, Action: "member_left"})
	if err != nil || len(withoutTarget.Events) != 1 || withoutTarget.Events[0].Target != nil {
		t.Fatalf("event without a target: %+v err=%v", withoutTarget.Events, err)
	}
	if err := s.db.Exec("DELETE FROM audit_events WHERE org_id = ?", org).Error; err != nil {
		t.Fatal(err)
	}
	expected := make([]uuid.UUID, 0, 101)
	for i := 0; i < 101; i++ {
		e := consumer.Event{EventID: uuid.New(), OrgID: org, OccurredAt: at.Add(time.Duration(i) * time.Second), Action: "member_joined", ActorEmail: "page@example.com", Details: json.RawMessage(`{}`)}
		if _, err := s.Insert(ctx, e); err != nil {
			t.Fatal(err)
		}
		expected = append(expected, e.EventID)
		if i == 99 {
			page, err := s.ListEvents(ctx, Filters{OrgID: org})
			if err != nil || page.Total != 100 || page.TotalCapped {
				t.Fatalf("100 count=%+v err=%v", page, err)
			}
		}
	}
	page, err := s.ListEvents(ctx, Filters{OrgID: org})
	if err != nil || page.Total != 100 || !page.TotalCapped {
		t.Fatalf("101 count=%+v err=%v", page, err)
	}
	// Restrict to 23 events to exercise three pages, including a short final page.
	end := at.Add(23 * time.Second)
	f := Filters{OrgID: org, To: &end}
	seen := []uuid.UUID{}
	for pageNumber := 0; pageNumber < 3; pageNumber++ {
		page, err := s.ListEvents(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 23 || page.TotalCapped {
			t.Fatalf("total=%d capped=%v", page.Total, page.TotalCapped)
		}
		hasNext := len(page.Events) > 10
		if hasNext {
			page.Events = page.Events[:10]
		}
		if hasNext != (pageNumber < 2) {
			t.Fatalf("page %d length %d", pageNumber, len(page.Events))
		}
		for _, e := range page.Events {
			seen = append(seen, e.EventID)
		}
		if hasNext {
			last := page.Events[len(page.Events)-1]
			f.After = &Cursor{OccurredAt: last.OccurredAt, EventID: last.EventID}
		}
	}
	if len(seen) != 23 {
		t.Fatalf("seen=%d", len(seen))
	}
	for i, id := range seen {
		if id != expected[22-i] {
			t.Fatalf("page index %d got %s want %s", i, id, expected[22-i])
		}
	}
}
