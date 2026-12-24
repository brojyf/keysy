package outbox

import (
	"context"

	"gorm.io/gorm"
)

type Row struct {
	EventID     string
	Payload     []byte
	Attempts    int
	Expired     bool
	LastAttempt bool
}

type Store struct{ DB *gorm.DB }

const claimSQL = `UPDATE public.outbox SET
	attempts = attempts + 1,
	next_attempt_at = clock_timestamp() + least(interval '30 seconds' * power(4, least(attempts, 4)), interval '1 hour')
WHERE event_id = (
	SELECT event_id FROM public.outbox
	WHERE failed_at IS NULL AND next_attempt_at <= clock_timestamp()
	ORDER BY next_attempt_at LIMIT 1
	FOR UPDATE SKIP LOCKED
)
RETURNING event_id, payload, attempts,
	created_at <= clock_timestamp() - interval '24 hours' AS expired,
	next_attempt_at >= created_at + interval '24 hours' AS last_attempt`

func (s Store) Claim(ctx context.Context) (Row, bool, error) {
	var row Row
	result := s.DB.WithContext(ctx).Raw(claimSQL).Scan(&row)
	return row, result.RowsAffected == 1, result.Error
}

func (s Store) Delete(ctx context.Context, eventID string) error {
	return s.DB.WithContext(ctx).Exec(`DELETE FROM public.outbox WHERE event_id = ?`, eventID).Error
}

func (s Store) Fail(ctx context.Context, eventID, reason string) error {
	return s.DB.WithContext(ctx).Exec(`UPDATE public.outbox SET failed_at = clock_timestamp(), failure_reason = ? WHERE event_id = ?`, reason, eventID).Error
}
