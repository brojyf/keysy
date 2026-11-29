package invitation

import "context"

// Cancel deletes a pending or expired invitation. The Owner cancels any invitation;
// Admins cancel only Developer invitations. No email is sent.
// The caller read takes no lock, as in ChangeRole. The role check is part of the DELETE,
// so a concurrent role change finishes first and the check reads the current row.
func (s Store) Cancel(ctx context.Context, callerID, orgID, invitationID string) error {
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
			WHERE id = ? AND org_id = ? AND (? OR role = 'developer')`, invitationID, orgID, caller.Role == "owner")
		if deleted.Error != nil {
			return deleted.Error
		}
		if deleted.RowsAffected == 1 {
			return nil
		}
	}
	// Nothing was deleted: a missing invitation returns 404 before 403 for every caller.
	var exists bool
	if err := db.Raw(`SELECT EXISTS (SELECT 1 FROM public.invitations WHERE id = ? AND org_id = ?)`,
		invitationID, orgID).Scan(&exists).Error; err != nil {
		return err
	}
	if !exists {
		return ErrInvitationNotFound
	}
	return ErrForbidden
}
