package member

import (
	"context"

	"gorm.io/gorm"
)

// TransferOwnership makes another member the Owner and the caller an Admin. Only the Owner can transfer.
// It locks the target's profile, the org row, then the caller's and target's member rows in user_id order,
// the same order as ChangeRole, Remove, and account purge, so it cannot deadlock with them.
func (s Store) TransferOwnership(ctx context.Context, callerID, orgID, targetID string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Account deletion locks this row FOR UPDATE, so the deletion either waits for this transfer or is seen by it.
		var active []int
		if err := tx.Raw("SELECT 1 FROM public.profiles WHERE id = ? AND deleted_at IS NULL FOR SHARE", targetID).Scan(&active).Error; err != nil {
			return err
		}
		if err := tx.Exec("SELECT 1 FROM public.orgs WHERE id = ? FOR KEY SHARE", orgID).Error; err != nil {
			return err
		}
		var members []struct{ UserID, Role, Email string }
		if err := tx.Raw(`SELECT members.user_id, members.role, profiles.email
			FROM public.members AS members
			JOIN public.profiles AS profiles ON profiles.id = members.user_id
			WHERE members.org_id = ? AND members.user_id IN (?, ?)
			AND (members.user_id <> ? OR profiles.deleted_at IS NULL)
			ORDER BY members.user_id FOR UPDATE OF members`, orgID, callerID, targetID, callerID).Scan(&members).Error; err != nil {
			return err
		}
		var callerRole, targetRole, callerEmail, targetEmail string
		for _, member := range members {
			if member.UserID == callerID {
				callerRole = member.Role
				callerEmail = member.Email
			}
			if member.UserID == targetID {
				targetRole = member.Role
				targetEmail = member.Email
			}
		}
		switch {
		case callerRole == "":
			return ErrOrgNotFound
		case targetRole == "":
			return ErrMemberNotFound
		case callerRole != "owner" || callerID == targetID:
			return ErrTransferForbidden
		case len(active) == 0:
			return ErrMemberDeleting
		}
		// members_one_owner_per_org is checked per statement, so the caller stops being the Owner first.
		if err := tx.Exec("UPDATE public.members SET role = 'admin' WHERE org_id = ? AND user_id = ?", orgID, callerID).Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE public.members SET role = 'owner' WHERE org_id = ? AND user_id = ?", orgID, targetID).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO public.outbox (type, payload) VALUES ('audit', jsonb_build_object(
			'org_id', CAST(? AS text), 'action', 'owner_transferred', 'actor_email', CAST(? AS text),
			'details', jsonb_build_object('member_email', CAST(? AS text), 'previous_role', CAST(? AS text))))`,
			orgID, callerEmail, targetEmail, targetRole).Error
	})
}
