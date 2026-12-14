// Package store writes audit events to Postgres.
package store

import (
	"context"

	"github.com/brojyf/keysy/audit/internal/consumer"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Store struct{ db *gorm.DB }

// Open pings with ctx instead of GORM's automatic ping, which ignores cancellation.
func Open(ctx context.Context, url string) (Store, error) {
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), DisableAutomaticPing: true})
	if err != nil {
		return Store{}, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return Store{}, err
	}
	return Store{db: db}, sqlDB.PingContext(ctx)
}

func (s Store) Insert(ctx context.Context, event consumer.Event) (bool, error) {
	result := s.db.WithContext(ctx).Exec(`INSERT INTO audit_events (event_id, org_id, occurred_at, action, actor_email, target, details) SELECT ?, ?, ?, ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM deleted_orgs WHERE org_id = ?) ON CONFLICT (event_id) DO NOTHING`, event.EventID, event.OrgID, event.OccurredAt, event.Action, event.ActorEmail, event.Target, string(event.Details), event.OrgID)
	return result.RowsAffected == 1, result.Error
}

func (s Store) DeleteOrg(ctx context.Context, orgID uuid.UUID) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`INSERT INTO deleted_orgs (org_id) VALUES (?) ON CONFLICT DO NOTHING`, orgID).Error; err != nil {
			return err
		}
		return tx.Exec(`DELETE FROM audit_events WHERE org_id = ?`, orgID).Error
	})
}
