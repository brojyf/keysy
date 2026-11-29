package invitation

import (
	"context"
	"errors"
)

var ErrInvitationChanged = errors.New("invitation status changed")

// Cancel deletes a pending or expired invitation. The Owner cancels any invitation;
// Admins cancel only Developer invitations. No email is sent.
// status is the status the caller saw ("pending" or "expired"). A renewal keeps the invitation ID,
// so the DELETE also checks the status: a delete meant for an expired invitation never removes a renewed one.
// The caller read takes no lock, as in ChangeRole. The role and status checks are part of the DELETE,
// so a concurrent role change or renewal finishes first and the checks read the current row.
func (s Store) Cancel(ctx context.Context, callerID, orgID, invitationID, status string) error {
	db := s.DB.WithContext(ctx)
	var caller struct{ Role string }
	if err := db.Raw(`SELECT members.role FROM public.members AS members
		JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
		WHERE members.org_id = ? AND members.user_id = ?`, orgID, callerID).Scan(&caller).Error; err != nil {
		return err
	}
	if caller.Role == "" {
		return ErrOrgNotFound
	}
	if caller.Role != "developer" {
		deleted := db.Exec(`DELETE FROM public.invitations
			WHERE id = ? AND org_id = ? AND (? OR role = 'developer')
			AND (started_at + make_interval(hours => ?) <= now()) = ?`,
			invitationID, orgID, caller.Role == "owner", expiryHours, status == "expired")
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected == 1 {
			return nil
		}
	}
	// Nothing was deleted: a missing invitation returns 404 before 403, and 403 before a changed status.
	var current struct{ Role string }
	if err := db.Raw(`SELECT role FROM public.invitations WHERE id = ? AND org_id = ?`,
		invitationID, orgID).Scan(&current).Error; err != nil {
		return err
	}
	if current.Role == "" {
		return ErrInvitationNotFound
	}
	if caller.Role == "developer" || caller.Role == "admin" && current.Role != "developer" {
		return ErrForbidden
	}
	return ErrInvitationChanged
}
