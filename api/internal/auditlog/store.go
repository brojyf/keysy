package auditlog

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Store struct{ DB *gorm.DB }

func (s Store) Role(ctx context.Context, userID, orgID string) (string, error) {
	var rows []struct{ Role string }
	err := s.DB.WithContext(ctx).Raw(`SELECT members.role FROM public.members AS members
 JOIN public.orgs AS orgs ON orgs.id = members.org_id
 JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
 WHERE members.org_id = ? AND members.user_id = ?`, orgID, userID).Scan(&rows).Error
	if len(rows) == 0 {
		return "", err
	}
	return rows[0].Role, err
}

func escapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}

func (s Store) ListEvents(ctx context.Context, orgID uuid.UUID, f filters) (page, error) {
	const pageSize = 10
	const totalLimit = 100

	db := s.DB.WithContext(ctx)
	base := db.Table("public.audit_events").Where("org_id = ?", orgID)
	if f.Actor != "" {
		base = base.Where(`actor_email ILIKE ? ESCAPE '\'`, "%"+escapeLike(f.Actor)+"%")
	}
	if f.Query != "" {
		pattern := "%" + escapeLike(f.Query) + "%"
		base = base.Where(`(actor_email ILIKE ? ESCAPE '\' OR target ILIKE ? ESCAPE '\')`, pattern, pattern)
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
	limited := base.Session(&gorm.Session{}).Select("1").Limit(totalLimit + 1)
	if err := db.Table("(?) AS t", limited).Count(&count).Error; err != nil {
		return page{}, err
	}
	// Start a fresh session so the cursor only limits the page.
	query := base.Session(&gorm.Session{})
	if f.After != nil {
		query = query.Where("(occurred_at, id) < (?, ?)", f.After.OccurredAt, f.After.ID)
	}
	var rows []struct {
		ID         uuid.UUID
		OccurredAt time.Time
		Action     string
		ActorEmail string
		Target     *string
		Details    json.RawMessage
	}
	if err := query.Select("id, occurred_at, action, actor_email, target, details").
		Order("occurred_at DESC, id DESC").Limit(pageSize + 1).Scan(&rows).Error; err != nil {
		return page{}, err
	}
	result := page{Total: int(min(count, totalLimit)), TotalCapped: count > totalLimit}
	if len(rows) > pageSize {
		last := rows[pageSize-1]
		next := encodeCursor(cursor{OccurredAt: last.OccurredAt, ID: last.ID})
		result.NextCursor = &next
		rows = rows[:pageSize]
	}
	result.Events = make([]event, 0, len(rows))
	for _, row := range rows {
		var details map[string]json.RawMessage
		if err := json.Unmarshal(row.Details, &details); err != nil {
			return page{}, err
		}
		result.Events = append(result.Events, event{
			ID: row.ID.String(), OccurredAt: row.OccurredAt.UTC().Format(time.RFC3339Nano),
			Action: row.Action, ActorEmail: row.ActorEmail, Target: row.Target, Details: details,
		})
	}
	return result, nil
}
