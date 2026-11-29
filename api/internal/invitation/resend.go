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
// It then locks the invitation row, so a concurrent resend or role change finishes first
// and every check reads the same, current row. Only one email is queued.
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
			Email, Role      string
			StartedAt        time.Time
			Expired, TooSoon bool
		}
		if err := tx.Raw(`SELECT email, role, started_at,
			started_at + make_interval(hours => ?) <= now() AS expired,
			last_sent_at + interval '24 hours' > now() AS too_soon
			FROM public.invitations WHERE id = ? AND org_id = ?
			FOR UPDATE`, expiryHours, invitationID, orgID).Scan(&row).Error; err != nil {
			return err
		}
		switch {
		case row.Email == "":
			return ErrInvitationNotFound
		case !canInvite(caller.Role, row.Role):
			return ErrForbidden
		case row.Expired:
			return ErrInvitationExpired
		case row.TooSoon:
			return ErrResendTooSoon
		}
		if err := tx.Exec(`UPDATE public.invitations SET last_sent_at = now() WHERE id = ?`, invitationID).Error; err != nil {
			return err
		}

		if err := s.useWindowSend(tx, orgID); err != nil {
			return err
		}
		expiresAt := row.StartedAt.Add(expiryHours * time.Hour).UTC()
		return s.queueInvitationEmail(tx, row.Email, caller.OrgName, caller.DisplayName, invitationID, expiresAt)
	})
}
