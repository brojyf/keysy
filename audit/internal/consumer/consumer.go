// Package consumer consumes audit events from Kafka and stores them in Postgres.
package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
)

type Event struct {
	EventID    uuid.UUID
	OrgID      uuid.UUID
	OccurredAt time.Time
	Action     string
	ActorEmail string
	Details    json.RawMessage
}

type Store interface {
	Insert(context.Context, Event) error
}
type Consumer struct {
	Client  *kgo.Client
	Store   Store
	Logger  *slog.Logger
	Backoff []time.Duration
	// InsertTimeout bounds each insert attempt, so a locked row or a dead connection leads to a retry.
	InsertTimeout time.Duration
}

func (c Consumer) Run(ctx context.Context) {
	for {
		fetches := c.Client.PollFetches(ctx)
		if ctx.Err() != nil || fetches.IsClientClosed() {
			return
		}
		for _, e := range fetches.Errors() {
			c.Logger.WarnContext(ctx, "audit fetch failed", "topic", e.Topic, "partition", e.Partition, "error", e.Err)
		}
		iter := fetches.RecordIter()
		for !iter.Done() {
			r := iter.Next()
			if !c.handle(ctx, r) {
				return
			}
			if err := c.Client.CommitRecords(ctx, r); err != nil {
				c.Logger.WarnContext(ctx, "audit commit failed", "topic", r.Topic, "partition", r.Partition, "offset", r.Offset, "error", err)
			}
		}
	}
}

func (c Consumer) handle(ctx context.Context, r *kgo.Record) bool {
	if ctx.Err() != nil {
		return false
	}
	var id string
	for _, h := range r.Headers {
		if h.Key == "id" {
			id = string(h.Value)
			break
		}
	}
	drop := func(reason string) bool {
		if ctx.Err() != nil {
			return false
		}
		c.Logger.ErrorContext(ctx, "audit event dropped", "event_id", id, "partition", r.Partition, "offset", r.Offset, "reason", reason)
		return true
	}
	eventID, err := uuid.Parse(id)
	if err != nil {
		id = "" // An invalid header can hold anything, such as an email, so it is not logged.
		return drop("missing_event_id")
	}
	var payload struct {
		OrgID      string          `json:"org_id"`
		Action     string          `json:"action"`
		ActorEmail string          `json:"actor_email"`
		Details    json.RawMessage `json:"details"`
	}
	if json.Unmarshal(r.Value, &payload) != nil {
		return drop("invalid_payload")
	}
	orgID, err := uuid.Parse(payload.OrgID)
	var details map[string]json.RawMessage
	if err != nil || payload.Action == "" || payload.ActorEmail == "" || json.Unmarshal(payload.Details, &details) != nil || details == nil {
		return drop("invalid_payload")
	}
	event := Event{EventID: eventID, OrgID: orgID, OccurredAt: r.Timestamp, Action: payload.Action, ActorEmail: payload.ActorEmail, Details: payload.Details}
	for attempt := 1; ; attempt++ {
		if ctx.Err() != nil {
			return false
		}
		insertCtx, cancel := context.WithTimeout(ctx, c.InsertTimeout)
		err := c.Store.Insert(insertCtx, event)
		cancel()
		if ctx.Err() != nil {
			return false
		}
		if err == nil {
			c.Logger.InfoContext(ctx, "audit event stored", "event_id", id, "action", event.Action, "attempts", attempt)
			return true
		}
		c.Logger.WarnContext(ctx, "audit insert failed", "event_id", id, "attempt", attempt, "error", err)
		delay := c.Backoff[min(attempt-1, len(c.Backoff)-1)]
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false
		case <-timer.C:
		}
	}
}
