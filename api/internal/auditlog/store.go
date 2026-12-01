package auditlog

import (
	"context"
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
