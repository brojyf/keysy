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
	// Target is who or what the action was done to. It is nil when the event has none.
	Target  *string
	Details json.RawMessage
}

type Store interface {
	Insert(context.Context, Event) (bool, error)
	DeleteOrg(context.Context, uuid.UUID) error
}
type Consumer struct {
	Client  *kgo.Client
	Store   Store
	Logger  *slog.Logger
	Backoff []time.Duration
	// InsertTimeout bounds each database attempt, so a locked row or a dead connection leads to a retry.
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
		Target     *string         `json:"target"` // Absent and null both leave it nil.
		Details    json.RawMessage `json:"details"`
	}
	if json.Unmarshal(r.Value, &payload) != nil {
		return drop("invalid_payload")
	}
	orgID, err := uuid.Parse(payload.OrgID)
	if err != nil {
		return drop("invalid_payload")
	}
	if payload.Action == "org_deleted" {
		attempts, ok := c.retry(ctx, id, "audit delete org failed", func(ctx context.Context) error {
			return c.Store.DeleteOrg(ctx, orgID)
		})
		if ok {
			c.Logger.InfoContext(ctx, "audit org events deleted", "event_id", id, "org_id", orgID, "attempts", attempts)
		}
		return ok
	}
	var details map[string]json.RawMessage
	if payload.Action == "" || payload.ActorEmail == "" || (payload.Target != nil && *payload.Target == "") || json.Unmarshal(payload.Details, &details) != nil || details == nil {
		return drop("invalid_payload")
	}
	event := Event{EventID: eventID, OrgID: orgID, OccurredAt: r.Timestamp, Action: payload.Action, ActorEmail: payload.ActorEmail, Target: payload.Target, Details: payload.Details}
	var inserted bool
	attempts, ok := c.retry(ctx, id, "audit insert failed", func(ctx context.Context) error {
		var err error
		inserted, err = c.Store.Insert(ctx, event)
		return err
	})
	if ok {
		message := "audit event stored"
		if !inserted {
			message = "audit event skipped"
		}
		c.Logger.InfoContext(ctx, message, "event_id", id, "action", event.Action, "attempts", attempts)
	}
	return ok
}

func (c Consumer) retry(ctx context.Context, id, failureMessage string, operation func(context.Context) error) (int, bool) {
	for attempt := 1; ; attempt++ {
		if ctx.Err() != nil {
			return attempt, false
		}
		attemptCtx, cancel := context.WithTimeout(ctx, c.InsertTimeout)
		err := operation(attemptCtx)
		cancel()
		if ctx.Err() != nil {
			return attempt, false
		}
		if err == nil {
			return attempt, true
		}
		c.Logger.WarnContext(ctx, failureMessage, "event_id", id, "attempt", attempt, "error", err)
		delay := c.Backoff[min(attempt-1, len(c.Backoff)-1)]
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return attempt, false
		case <-timer.C:
		}
	}
}
