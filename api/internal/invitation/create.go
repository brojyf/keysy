package invitation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
)

var (
	ErrOrgNotFound      = errors.New("organization not found")
	ErrForbidden        = errors.New("invitation forbidden")
	ErrAlreadyMember    = errors.New("email already belongs to a member")
	ErrInvitationExists = errors.New("pending invitation exists")
	ErrLimitReached     = errors.New("invitation limit reached")
)

func canInvite(callerRole, role string) bool {
	return callerRole == "owner" || callerRole == "admin" && role == "developer"
}

type invitationEmail struct {
	To       string `json:"to"`
	Template struct {
		ID        string            `json:"id"`
		Variables map[string]string `json:"variables"`
	} `json:"template"`
}

func (s Store) Create(ctx context.Context, callerID, orgID, email, role string) (Invitation, error) {
	var created Invitation
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var caller struct{ Role, DisplayName, Email, OrgName string }
		if err := tx.Raw(`SELECT members.role, profiles.display_name, profiles.email, orgs.name AS org_name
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
		if !canInvite(caller.Role, role) {
			return ErrForbidden
		}

		var row struct {
			ID        string
			StartedAt time.Time
		}
		if err := tx.Raw(`INSERT INTO public.invitations AS invitations (org_id, email, role, invited_by_email)
			VALUES (?, ?, ?, ?)
			ON CONFLICT (org_id, email) DO UPDATE
			SET role = excluded.role, started_at = now(), last_sent_at = now(), invited_by_email = excluded.invited_by_email
			WHERE invitations.started_at + make_interval(hours => ?) <= now()
			AND (? = 'owner' OR invitations.role = 'developer')
			RETURNING invitations.id, invitations.started_at`, orgID, email, role, caller.Email, expiryHours, caller.Role).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID == "" {
			var expired bool
			if err := tx.Raw(`SELECT started_at + make_interval(hours => ?) <= now() FROM public.invitations
				WHERE org_id = ? AND email = ?`, expiryHours, orgID, email).Scan(&expired).Error; err != nil {
				return err
			}
			if expired {
				return ErrForbidden
			}
			return ErrInvitationExists
		}

		var member bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM public.members AS members
			JOIN public.profiles AS profiles ON profiles.id = members.user_id
			WHERE members.org_id = ? AND lower(profiles.email) = ?)`, orgID, email).Scan(&member).Error; err != nil {
			return err
		}
		if member {
			return ErrAlreadyMember
		}

		if err := s.useWindowSend(tx, orgID); err != nil {
			return err
		}
		expiresAt := row.StartedAt.Add(expiryHours * time.Hour).UTC()
		if err := s.queueInvitationEmail(tx, email, caller.OrgName, caller.DisplayName, row.ID, expiresAt); err != nil {
			return err
		}
		created = Invitation{ID: row.ID, Email: email, Role: role, Status: "pending", ExpiresAt: expiresAt}
		return nil
	})
	return created, err
}

func (s Store) useWindowSend(tx *gorm.DB, orgID string) error {
	result := tx.Exec(`UPDATE public.orgs SET
		invitation_window_started_at = CASE WHEN invitation_window_started_at IS NULL
			OR invitation_window_started_at + interval '24 hours' <= now() THEN now() ELSE invitation_window_started_at END,
		invitation_window_sends = CASE WHEN invitation_window_started_at IS NULL
			OR invitation_window_started_at + interval '24 hours' <= now() THEN 1 ELSE invitation_window_sends + 1 END
		WHERE id = ? AND (invitation_window_started_at IS NULL
			OR invitation_window_started_at + interval '24 hours' <= now()
			OR invitation_window_sends < ?)`, orgID, windowSends)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrLimitReached
	}
	return nil
}

func (s Store) queueInvitationEmail(tx *gorm.DB, to, orgName, inviterName, invitationID string, expiresAt time.Time) error {
	message := invitationEmail{To: to}
	message.Template.ID = "invitation"
	message.Template.Variables = map[string]string{
		"ORG_NAME":       orgName,
		"INVITER_NAME":   inviterName,
		"INVITATION_URL": strings.TrimRight(s.WebAppURL, "/") + "/invitations/" + invitationID,
		"EXPIRY_DATE":    expiresAt.Format("January 2, 2006"),
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return tx.Exec(`INSERT INTO public.outbox (type, payload) VALUES ('email', CAST(? AS jsonb))`, string(payload)).Error
}
