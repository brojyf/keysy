package invitation

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

var (
	ErrInvitationExpired = errors.New("invitation expired")
	ErrResendTooSoon     = errors.New("invitation sent less than 24 hours ago")
)

// Resend emails a pending invitation again. The 7-day period, the role, and invited_by_email stay the same;
// only last_sent_at changes. Expired invitations are renewed through Create instead.
// Like Create, it locks the org row with FOR KEY SHARE first, so it never deadlocks with org deletion.
// The conditional update waits for a concurrent resend and then checks last_sent_at again, so only one email is queued.
func (s Store) Resend(ctx context.Context, callerID, orgID, invitationID string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var caller struct{ Role, DisplayName, OrgName string }
		if err := tx.Raw(`SELECT members.role, profiles.display_name, orgs.name AS org_name
			FROM public.members AS members
			JOIN public.orgs AS orgs ON orgs.id = members.org_id
			JOIN public.profiles AS profiles ON profiles.id = members.user_id AND profiles.deleted_at IS NULL
			WHERE members.org_id = ? AND members.user_id = ?
			FOR KEY SHARE OF orgs`, orgID, callerID).Scan(&caller).Error; err != nil {
			return err
		}
		if caller.Role == "" {
			return ErrOrgNotFound
		}

		var row struct {
			Email     string
			StartedAt time.Time
		}
		if caller.Role != "developer" {
			if err := tx.Raw(`UPDATE public.invitations SET last_sent_at = now()
				WHERE id = ? AND org_id = ?
				AND started_at + make_interval(hours => ?) > now()
				AND last_sent_at + interval '24 hours' <= now()
				AND (? = 'owner' OR role = 'developer')
				RETURNING email, started_at`, invitationID, orgID, expiryHours, caller.Role).Scan(&row).Error; err != nil {
				return err
			}
		}
		if row.Email == "" {
			return resendRejection(tx, caller.Role, orgID, invitationID)
		}

		if err := s.useWindowSend(tx, orgID); err != nil {
			return err
		}
		expiresAt := row.StartedAt.Add(expiryHours * time.Hour).UTC()
		return s.queueInvitationEmail(tx, row.Email, caller.OrgName, caller.DisplayName, invitationID, expiresAt)
	})
}

// resendRejection reads the invitation again to report why Resend did not update it.
// The order is: missing, not allowed, expired, sent too recently.
func resendRejection(tx *gorm.DB, callerRole, orgID, invitationID string) error {
	var rows []struct {
		Role    string
		Expired bool
	}
	if err := tx.Raw(`SELECT role, started_at + make_interval(hours => ?) <= now() AS expired
		FROM public.invitations WHERE id = ? AND org_id = ?`, expiryHours, invitationID, orgID).Scan(&rows).Error; err != nil {
		return err
	}
	switch {
	case len(rows) == 0:
		return ErrInvitationNotFound
	case !canInvite(callerRole, rows[0].Role):
		return ErrForbidden
	case rows[0].Expired:
		return ErrInvitationExpired
	default:
		return ErrResendTooSoon
	}
}
