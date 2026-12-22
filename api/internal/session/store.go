package session

import (
	"context"
	"time"

	"github.com/brojyf/keysy/api/internal/clilogin"
	"gorm.io/gorm"
)

type Session struct {
	ID         string
	Client     string // web or cli.
	UserAgent  string // Only for web.
	DeviceName string // Only for cli.
	LastUsedAt time.Time
}

type Store struct{ DB *gorm.DB }

// List and Revoke use SECURITY DEFINER functions for web sessions because the api role cannot access schema auth.
// CLI tokens are ordinary rows.
func (s Store) List(ctx context.Context, userID string) ([]Session, error) {
	sessions := make([]Session, 0)
	err := s.DB.WithContext(ctx).Raw(`SELECT id, 'web' AS client, coalesce(user_agent, '') AS user_agent, '' AS device_name, last_used_at
		FROM public.list_user_sessions(?)
		UNION ALL
		SELECT id, 'cli', '', device_name, last_used_at
		FROM public.cli_tokens WHERE user_id = ? AND last_used_at > now() - make_interval(days => ?)
		ORDER BY last_used_at DESC`, userID, userID, clilogin.TokenIdleDays).Scan(&sessions).Error
	return sessions, err
}

func (s Store) Revoke(ctx context.Context, userID, sessionID string) (bool, error) {
	var revoked bool
	err := s.DB.WithContext(ctx).Raw(`SELECT public.revoke_user_session(?, ?)`, userID, sessionID).Scan(&revoked).Error
	if err != nil || revoked {
		return revoked, err
	}
	deleted := s.DB.WithContext(ctx).Exec(`DELETE FROM public.cli_tokens WHERE id = ? AND user_id = ?`, sessionID, userID)
	return deleted.RowsAffected > 0, deleted.Error
}
