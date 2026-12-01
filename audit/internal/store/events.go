package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Cursor struct {
	OccurredAt time.Time
	EventID    uuid.UUID
}
type Filters struct {
	OrgID                uuid.UUID
	Actor, Action, Query string
	From, To             *time.Time
	After                *Cursor
}
type AuditEvent struct {
	EventID    uuid.UUID       `json:"id"`
	OccurredAt time.Time       `json:"occurredAt"`
	Action     string          `json:"action"`
	ActorEmail string          `json:"actorEmail"`
	Details    json.RawMessage `json:"details"`
}
type EventPage struct {
	Events      []AuditEvent
	Total       int64
	TotalCapped bool
}

func escapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

func (s Store) ListEvents(ctx context.Context, f Filters) (EventPage, error) {
	base := s.db.WithContext(ctx).Table("audit_events").Where("org_id = ?", f.OrgID)
	if f.Actor != "" {
		base = base.Where(`actor_email ILIKE ? ESCAPE '\'`, "%"+escapeLike(f.Actor)+"%")
	}
	if f.Query != "" {
		pattern := "%" + escapeLike(f.Query) + "%"
		base = base.Where(`(actor_email ILIKE ? ESCAPE '\' OR details->>'member_email' ILIKE ? ESCAPE '\' OR details->>'invited_by_email' ILIKE ? ESCAPE '\')`, pattern, pattern, pattern)
	}
	if f.Action != "" {
		base = base.Where("action = ?", f.Action)
	}
	if f.From != nil {
		base = base.Where("occurred_at >= ?", *f.From)
	}
	if f.To != nil {
		base = base.Where("occurred_at < ?", *f.To)
	}
	var count int64
	if err := s.db.WithContext(ctx).Table("(?) AS t", base.Session(&gorm.Session{}).Select("1").Limit(101)).Count(&count).Error; err != nil {
		return EventPage{}, err
	}
	page := EventPage{Events: make([]AuditEvent, 0), Total: min(count, 100), TotalCapped: count > 100}
	// Start a fresh session so the count subquery's SELECT and LIMIT cannot affect the page.
	query := base.Session(&gorm.Session{})
	if f.After != nil {
		query = query.Where("(occurred_at, event_id) < (?, ?)", f.After.OccurredAt, f.After.EventID)
	}
	err := query.Select("event_id, occurred_at, action, actor_email, details").Order("occurred_at DESC, event_id DESC").Limit(11).Scan(&page.Events).Error
	for i := range page.Events {
		page.Events[i].OccurredAt = page.Events[i].OccurredAt.UTC()
	}
	return page, err
}
