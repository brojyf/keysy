package outbox

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/pgtest"
	"github.com/twmb/franz-go/pkg/kgo"
	"gorm.io/gorm"
)

const (
	olderEmailID      = "30000000-0000-0000-0000-000000000002"
	newerEmailID      = "30000000-0000-0000-0000-000000000001"
	olderEmailPayload = `{"to": "ada@example.com", "template": {"id": "deletion-cancelled", "variables": {"DISPLAY_NAME": "Ada"}}}`
	newerEmailPayload = `{"to": "grace@example.com", "template": {"id": "account-deleted", "variables": {"DISPLAY_NAME": "Grace"}}}`
)

type fakeProducer struct {
	err error
	// failEventID fails only the record with this event ID.
	failEventID string
	// failCalls fails every record of the first failCalls calls.
	failCalls int
	calls     int
	published []*kgo.Record
}

// ProduceSync returns results in reverse order because franz-go returns them in completion order.
func (p *fakeProducer) ProduceSync(_ context.Context, records ...*kgo.Record) kgo.ProduceResults {
	p.calls++
	results := make(kgo.ProduceResults, len(records))
	for i, record := range records {
		err := p.err
		if p.calls <= p.failCalls {
			err = errors.New("broker unavailable")
		}
		if p.failEventID != "" && len(record.Headers) == 1 && string(record.Headers[0].Value) == p.failEventID {
			err = errors.New("record rejected")
		}
		if err == nil {
			p.published = append(p.published, record)
		}
		results[len(records)-1-i] = kgo.ProduceResult{Record: record, Err: err}
	}
	return results
}

func remainingEventIDs(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var eventIDs []string
	if err := db.Raw(`SELECT event_id FROM public.outbox ORDER BY event_id`).Scan(&eventIDs).Error; err != nil {
		t.Fatal(err)
	}
	return eventIDs
}

func TestRelayPostgres(t *testing.T) {
	db := pgtest.Open(t)
	reset := func(t *testing.T) {
		t.Helper()
		if err := db.Exec(`TRUNCATE public.outbox`).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO public.outbox (event_id, type, payload, created_at) VALUES
			(?, 'email', ?, '2026-11-24T10:00:01Z'),
			(?, 'email', ?, '2026-11-24T10:00:00Z')`, newerEmailID, newerEmailPayload, olderEmailID, olderEmailPayload).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	t.Run("publishes then deletes", func(t *testing.T) {
		reset(t)
		producer := &fakeProducer{}
		published, err := Relay{DB: db, Producer: producer}.publishBatch(ctx)
		if err != nil || published != 2 || len(producer.published) != 2 {
			t.Fatalf("published=%d records=%d err=%v", published, len(producer.published), err)
		}
		for i, want := range []struct {
			id        string
			payload   string
			timestamp time.Time
		}{
			{olderEmailID, olderEmailPayload, time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)},
			{newerEmailID, newerEmailPayload, time.Date(2026, 11, 24, 10, 0, 1, 0, time.UTC)},
		} {
			record := producer.published[i]
			if record.Topic != "keysy.email" || string(record.Value) != want.payload || record.Key != nil ||
				!record.Timestamp.Equal(want.timestamp) || len(record.Headers) != 1 ||
				record.Headers[0].Key != "id" || string(record.Headers[0].Value) != want.id {
				t.Fatalf("unexpected email record %d: %+v", i, record)
			}
		}
		if remaining := remainingEventIDs(t, db); len(remaining) != 0 {
			t.Fatalf("rows left after publish: %v", remaining)
		}
	})

	t.Run("keeps rows when Kafka fails", func(t *testing.T) {
		reset(t)
		producer := &fakeProducer{err: errors.New("broker unavailable")}
		if _, err := (Relay{DB: db, Producer: producer}).publishBatch(ctx); err == nil {
			t.Fatal("publish failure not returned")
		}
		if remaining := remainingEventIDs(t, db); len(remaining) != 2 {
			t.Fatalf("rows deleted after failed publish: %v", remaining)
		}
	})

	t.Run("deletes only acknowledged rows", func(t *testing.T) {
		reset(t)
		producer := &fakeProducer{failEventID: newerEmailID}
		if _, err := (Relay{DB: db, Producer: producer}).publishBatch(ctx); err == nil {
			t.Fatal("partial publish failure not returned")
		}
		if remaining := remainingEventIDs(t, db); !slices.Equal(remaining, []string{newerEmailID}) {
			t.Fatalf("unexpected rows left: %v", remaining)
		}
	})

	t.Run("skips rows another relay holds", func(t *testing.T) {
		reset(t)
		other := db.WithContext(ctx).Begin()
		if err := other.Exec(`SELECT 1 FROM public.outbox WHERE event_id = ? FOR UPDATE`, olderEmailID).Error; err != nil {
			t.Fatal(err)
		}
		producer := &fakeProducer{}
		published, err := Relay{DB: db, Producer: producer}.publishBatch(ctx)
		if err := other.Rollback().Error; err != nil {
			t.Fatal(err)
		}
		if err != nil || published != 1 || len(producer.published) != 1 ||
			len(producer.published[0].Headers) != 1 || string(producer.published[0].Headers[0].Value) != newerEmailID {
			t.Fatalf("published=%d err=%v", published, err)
		}
		if remaining := remainingEventIDs(t, db); !slices.Equal(remaining, []string{olderEmailID}) {
			t.Fatalf("unexpected rows left: %v", remaining)
		}
	})

	// runUntilDrained runs the relay until the outbox is empty, then stops it.
	runUntilDrained := func(t *testing.T, producer *fakeProducer) {
		t.Helper()
		runCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			Relay{DB: db, Producer: producer}.Run(runCtx)
		}()
		for len(remainingEventIDs(t, db)) != 0 {
			if ctx.Err() != nil {
				t.Fatal("relay did not drain the outbox")
			}
			time.Sleep(10 * time.Millisecond)
		}
		stop()
		<-done
	}

	t.Run("run drains and stops", func(t *testing.T) {
		reset(t)
		runUntilDrained(t, &fakeProducer{})
	})

	t.Run("run retries after a failed publish", func(t *testing.T) {
		reset(t)
		producer := &fakeProducer{failCalls: 1}
		runUntilDrained(t, producer)
		if producer.calls != 2 || len(producer.published) != 2 {
			t.Fatalf("calls=%d published=%d, want 2 calls and 2 records", producer.calls, len(producer.published))
		}
	})
}
