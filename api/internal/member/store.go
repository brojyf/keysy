package member

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

type Member struct {
	UserID   string `json:"userId"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Role     string `json:"role"`
	Deleting bool   `json:"deleting"`
}

type Store struct{ DB *gorm.DB }

// List returns no rows when the org is missing, deleted, or the caller is not a member or is deleted.
// Members with profiles scheduled for deletion are returned with Deleting true.
// The order is not specified; clients sort the list.
func (s Store) List(ctx context.Context, userID, orgID string) ([]Member, error) {
	members := make([]Member, 0)
	err := s.DB.WithContext(ctx).Raw(`SELECT members.user_id, profiles.display_name AS name, profiles.email, members.role,
		profiles.deleted_at IS NOT NULL AS deleting
		FROM public.members AS members
		JOIN public.orgs AS orgs ON orgs.id = members.org_id
		JOIN public.profiles AS profiles ON profiles.id = members.user_id
		WHERE members.org_id = ? AND EXISTS (SELECT 1 FROM public.members AS caller
			JOIN public.profiles AS caller_profile ON caller_profile.id = caller.user_id AND caller_profile.deleted_at IS NULL
			WHERE caller.org_id = members.org_id AND caller.user_id = ?)`, orgID, userID).Scan(&members).Error
	return members, err
}

var (
	ErrOrgNotFound       = errors.New("organization not found")
	ErrMemberNotFound    = errors.New("member not found")
	ErrRemoveForbidden   = errors.New("member removal forbidden")
	ErrOwnerCannotLeave  = errors.New("owner cannot leave")
	ErrRoleForbidden     = errors.New("member role change forbidden")
	ErrMemberDeleting    = errors.New("member scheduled for deletion")
	ErrTransferForbidden = errors.New("owner transfer forbidden")
)

func canRemove(callerRole, targetRole string) bool {
	return callerRole == "owner" && (targetRole == "admin" || targetRole == "developer") || callerRole == "admin" && targetRole == "developer"
}

func (s Store) Remove(ctx context.Context, callerID, orgID, targetID string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the org row first so org deletion, which cascades to member rows in its own order, waits for this removal or makes it wait.
		// FOR KEY SHARE does not block renames.
		if err := tx.Exec("SELECT 1 FROM public.orgs WHERE id = ? FOR KEY SHARE", orgID).Error; err != nil {
			return err
		}
		var members []struct{ UserID, Role, Email string }
		// Consistent order prevents deadlocks. Lock rows because deletion and future role or owner changes write them.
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
		if callerRole == "" {
			return ErrOrgNotFound
		}
		if callerID == targetID {
			return ErrRemoveForbidden
		}
		if targetRole == "" {
			return ErrMemberNotFound
		}
		if !canRemove(callerRole, targetRole) {
			return ErrRemoveForbidden
		}
		if err := tx.Exec("DELETE FROM public.members WHERE org_id = ? AND user_id = ?", orgID, targetID).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO public.outbox (type, payload) VALUES ('audit', jsonb_build_object(
			'org_id', CAST(? AS text), 'action', 'member_removed', 'actor_email', CAST(? AS text),
			'details', jsonb_build_object('member_email', CAST(? AS text), 'role', CAST(? AS text))))`,
			orgID, callerEmail, targetEmail, targetRole).Error
	})
}

func (s Store) Leave(ctx context.Context, callerID, orgID string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var member struct{ Role, Email string }
		// Lock only this member row, so org deletion and member removal cannot deadlock with leave.
		// A committed owner transfer is seen when this lock is acquired.
		if err := tx.Raw(`SELECT members.role, profiles.email FROM public.members AS members
			JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
			WHERE members.org_id = ? AND members.user_id = ? FOR UPDATE OF members`, orgID, callerID).Scan(&member).Error; err != nil {
			return err
		}
		if member.Role == "" {
			return ErrOrgNotFound
		}
		if member.Role == "owner" {
			return ErrOwnerCannotLeave
		}
		if err := tx.Exec("DELETE FROM public.members WHERE org_id = ? AND user_id = ?", orgID, callerID).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO public.outbox (type, payload) VALUES ('audit', jsonb_build_object(
			'org_id', CAST(? AS text), 'action', 'member_left', 'actor_email', CAST(? AS text),
			'details', jsonb_build_object('member_email', CAST(? AS text), 'role', CAST(? AS text))))`,
			orgID, member.Email, member.Email, member.Role).Error
	})
}
