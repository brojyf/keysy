package invitation

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

var ErrInvitationNotFound = errors.New("invitation not found")
var ErrInvitationAccountMismatch = errors.New("invitation account mismatch")

// ChangeRole sets the role of a pending or expired invitation. Only the Owner can change it.
// The 7-day period and the last send time stay the same, and no email is sent.
// The caller read takes no lock. The invitation row is locked in a transaction, so the
// response matches one version of the row, even when the invitation is renewed at the same time.
// A caller demoted at the same instant can still change one role, as in Create.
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
		// A missing invitation returns 404 before 403 for every caller.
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
		// Lock the row so the role check, the write, and the response all use one version of it.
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
			return nil // Same role: leave the row unwritten.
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
