package invitation

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

var ErrInvitationNotFound = errors.New("invitation not found")
var ErrInvitationAccountMismatch = errors.New("invitation account mismatch")

func (s Store) ChangeRole(ctx context.Context, callerID, orgID, invitationID, role string) (Invitation, error) {
	db := s.DB.WithContext(ctx)
	var caller struct{ Role string }
	if err := db.Raw(`SELECT members.role FROM public.members AS members
		JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
		WHERE members.org_id = ? AND members.user_id = ?`, orgID, callerID).Scan(&caller).Error; err != nil {
		return Invitation{}, err
	}
	if caller.Role == "" {
		return Invitation{}, ErrOrgNotFound
	}
	if caller.Role != "owner" {
		var exists bool
		if err := db.Raw(`SELECT EXISTS (SELECT 1 FROM public.invitations WHERE id = ? AND org_id = ?)`,
			invitationID, orgID).Scan(&exists).Error; err != nil {
			return Invitation{}, err
		}
		if !exists {
			return Invitation{}, ErrInvitationNotFound
		}
		return Invitation{}, ErrForbidden
	}

	var changed Invitation
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw(`SELECT id, email, role,
			CASE WHEN started_at + make_interval(hours => ?) <= now() THEN 'expired' ELSE 'pending' END AS status,
			started_at + make_interval(hours => ?) AS expires_at
			FROM public.invitations WHERE id = ? AND org_id = ? FOR NO KEY UPDATE`,
			expiryHours, expiryHours, invitationID, orgID).Scan(&changed).Error; err != nil {
			return err
		}
		if changed.ID == "" {
			return ErrInvitationNotFound
		}
		if changed.Role == role {
			return nil
		}
		changed.Role = role
		return tx.Exec(`UPDATE public.invitations SET role = ? WHERE id = ?`, role, invitationID).Error
	})
	if err != nil {
		return Invitation{}, err
	}
	changed.ExpiresAt = changed.ExpiresAt.UTC()
	return changed, nil
}
