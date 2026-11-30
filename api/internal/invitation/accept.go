package invitation

import (
	"context"
	"errors"
	"net/http"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/brojyf/keysy/api/internal/org"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Accept locks the profile, org, invitation, and member in that order. This
// matches account purge and org deletion and keeps the invitation locked until deletion.
func (s Store) Accept(ctx context.Context, callerID, invitationID string) (org.Membership, error) {
	var membership org.Membership
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var profile struct{ Email string }
		result := tx.Raw(`SELECT email FROM public.profiles WHERE id = ? AND deleted_at IS NULL FOR SHARE`, callerID).Scan(&profile)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return org.ErrAccountDeleting
		}

		var locked struct{ ID string }
		result = tx.Raw(`SELECT orgs.id FROM public.invitations AS invitations
			JOIN public.orgs AS orgs ON orgs.id = invitations.org_id
			WHERE invitations.id = ? AND invitations.email = lower(?)
			AND invitations.started_at + make_interval(hours => ?) > now()
			FOR KEY SHARE OF orgs`, invitationID, profile.Email, expiryHours).Scan(&locked)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrInvitationNotFound
		}

		var invitation struct{ Role, InvitedByEmail, OrgID string }
		result = tx.Raw(`SELECT role, invited_by_email, org_id FROM public.invitations
			WHERE id = ? AND email = lower(?) AND started_at + make_interval(hours => ?) > now()
			FOR UPDATE`, invitationID, profile.Email, expiryHours).Scan(&invitation)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrInvitationNotFound
		}
		result = tx.Exec(`INSERT INTO public.members (org_id, user_id, role) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, invitation.OrgID, callerID, invitation.Role)
		if result.Error != nil {
			return result.Error
		}
		inserted := result.RowsAffected == 1
		if err := tx.Exec(`DELETE FROM public.invitations WHERE id = ?`, invitationID).Error; err != nil {
			return err
		}
		if inserted {
			if err := tx.Exec(`INSERT INTO public.outbox (type, payload) VALUES ('audit', jsonb_build_object(
				'org_id', CAST(? AS text), 'action', 'member_joined', 'actor_email', CAST(? AS text),
				'details', jsonb_build_object('member_email', CAST(? AS text), 'role', CAST(? AS text),
					'invited_by_email', CAST(? AS text))))`,
				invitation.OrgID, profile.Email, profile.Email, invitation.Role, invitation.InvitedByEmail).Error; err != nil {
				return err
			}
		}
		return tx.Raw(`SELECT orgs.id, orgs.name, members.role,
			(SELECT count(*) FROM public.members AS org_members WHERE org_members.org_id = orgs.id) AS member_count
			FROM public.orgs AS orgs JOIN public.members AS members ON members.org_id = orgs.id
			WHERE orgs.id = ? AND members.user_id = ?`, invitation.OrgID, callerID).Scan(&membership).Error
	})
	if err != nil {
		return org.Membership{}, err
	}
	return membership, nil
}

type Accepter interface {
	Accept(context.Context, string, string) (org.Membership, error)
}

func Accept(invitations Accepter) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if c.Request.Context().Err() != nil {
			return
		}
		id, err := uuid.Parse(c.Param("invitationId"))
		if err != nil || c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid invitation ID without a query string or request body.")
			return
		}
		membership, err := invitations.Accept(c.Request.Context(), c.GetString("user_id"), id.String())
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, org.ErrAccountDeleting):
			middleware.Error(c, http.StatusForbidden, "ACCOUNT_DELETING", "Your account is being deleted. Cancel the deletion to accept an invitation.")
		case errors.Is(err, ErrInvitationNotFound):
			middleware.Error(c, http.StatusNotFound, "INVITATION_NOT_FOUND", "The invitation was not found.")
		case err != nil:
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The invitation could not be accepted. Try again later.")
		default:
			c.JSON(http.StatusOK, membership)
		}
	}
}
