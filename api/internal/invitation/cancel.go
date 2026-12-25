package invitation

import "context"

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
