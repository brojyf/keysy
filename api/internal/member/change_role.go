package member

import (
	"context"

	"gorm.io/gorm"
)

// ChangeRole sets an Admin's or Developer's role to admin or developer. Only the Owner can change it.
// A role change queues a member_role_changed audit event. Changing to the current role returns the member unchanged.
// It locks the target's profile, the org row, then the caller's and target's member rows in user_id order,
// the same order as account purge and Remove, so it cannot deadlock with them.
func (s Store) ChangeRole(ctx context.Context, callerID, orgID, targetID, role string) (Member, error) {
	var changed Member
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Account deletion locks this row FOR UPDATE, so the deletion either waits for this change or is seen by it.
		var active []int
		if err := tx.Raw("SELECT 1 FROM public.profiles WHERE id = ? AND deleted_at IS NULL FOR SHARE", targetID).Scan(&active).Error; err != nil {
			return err
		}
		if err := tx.Exec("SELECT 1 FROM public.orgs WHERE id = ? FOR KEY SHARE", orgID).Error; err != nil {
			return err
		}
		var members []Member
		if err := tx.Raw(`SELECT members.user_id, profiles.display_name AS name, profiles.email, members.role
			FROM public.members AS members
			JOIN public.profiles AS profiles ON profiles.id = members.user_id
			WHERE members.org_id = ? AND members.user_id IN (?, ?)
			AND (members.user_id <> ? OR profiles.deleted_at IS NULL)
			ORDER BY members.user_id FOR UPDATE OF members`, orgID, callerID, targetID, callerID).Scan(&members).Error; err != nil {
			return err
		}
		var callerRole, callerEmail string
		var target Member
		for _, member := range members {
			if member.UserID == callerID {
				callerRole, callerEmail = member.Role, member.Email
			}
			if member.UserID == targetID {
				target = member
			}
		}
		switch {
		case callerRole == "":
			return ErrOrgNotFound
		case target.Role == "":
			return ErrMemberNotFound
		case callerRole != "owner" || target.Role == "owner":
			return ErrRoleForbidden
		case len(active) == 0:
			return ErrMemberDeleting
		}
		if target.Role != role {
			if err := tx.Exec("UPDATE public.members SET role = ? WHERE org_id = ? AND user_id = ?", role, orgID, targetID).Error; err != nil {
				return err
			}
			if err := tx.Exec(`INSERT INTO public.outbox (type, payload) VALUES ('audit', jsonb_build_object(
				'org_id', CAST(? AS text), 'action', 'member_role_changed', 'actor_email', CAST(? AS text),
				'details', jsonb_build_object('member_email', CAST(? AS text), 'role', CAST(? AS text))))`,
				orgID, callerEmail, target.Email, role).Error; err != nil {
				return err
			}
			target.Role = role
		}
		changed = target
		return nil
	})
	if err != nil {
		return Member{}, err
	}
	return changed, nil
}
