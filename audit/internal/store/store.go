// Package store writes audit events to Postgres.
package store

import (
	"context"

	"github.com/brojyf/keysy/audit/internal/consumer"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Store struct{ db *gorm.DB }

func Open(url string) (Store, error) {
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	return Store{db: db}, err
}

func (s Store) Insert(ctx context.Context, event consumer.Event) error {
	return s.db.WithContext(ctx).Exec(`INSERT INTO audit_events (event_id, org_id, occurred_at, action, actor_email, details) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (event_id) DO NOTHING`, event.EventID, event.OrgID, event.OccurredAt, event.Action, event.ActorEmail, string(event.Details)).Error
}
