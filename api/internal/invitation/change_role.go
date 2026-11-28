package invitation

import (
	"context"
	"errors"
)

var ErrInvitationNotFound = errors.New("invitation not found")

// ChangeRole sets the role of a pending or expired invitation. Only the Owner can change it.
// The 7-day period and the last send time stay the same, and no email is sent.
// It runs without a transaction: the caller read takes no lock and the update is the only write.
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
	if err := db.Raw(`UPDATE public.invitations SET role = ? WHERE id = ? AND org_id = ? AND role <> ?
		RETURNING id, email, role,
		CASE WHEN started_at + make_interval(hours => ?) <= now() THEN 'expired' ELSE 'pending' END AS status,
		started_at + make_interval(hours => ?) AS expires_at`,
		role, invitationID, orgID, role, expiryHours, expiryHours).Scan(&changed).Error; err != nil {
		return Invitation{}, err
	}
	if changed.ID == "" {
		// The role is already set or the invitation is missing: read it without rewriting the row.
		if err := db.Raw(`SELECT id, email,
			CASE WHEN started_at + make_interval(hours => ?) <= now() THEN 'expired' ELSE 'pending' END AS status,
			started_at + make_interval(hours => ?) AS expires_at
			FROM public.invitations WHERE id = ? AND org_id = ?`,
			expiryHours, expiryHours, invitationID, orgID).Scan(&changed).Error; err != nil {
			return Invitation{}, err
		}
		// The update saw the requested role. Another request can change it before this read.
		changed.Role = role
	}
	if changed.ID == "" {
		return Invitation{}, ErrInvitationNotFound
	}
	changed.ExpiresAt = changed.ExpiresAt.UTC()
	return changed, nil
}
