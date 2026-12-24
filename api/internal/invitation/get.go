package invitation

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func (s Store) GetForInvitee(ctx context.Context, callerID, invitationID string) (InviteeInvitation, error) {
	var row struct {
		InviteeInvitation
		EmailMatches bool
	}
	result := s.DB.WithContext(ctx).Raw(`SELECT invitations.id, orgs.name AS org_name, invitations.role, invitations.invited_by_email,
		COALESCE(invitations.email = lower(profiles.email), false) AS email_matches
		FROM public.invitations AS invitations
		JOIN public.orgs AS orgs ON orgs.id = invitations.org_id
		LEFT JOIN public.profiles AS profiles ON profiles.id = ?
		WHERE invitations.id = ? AND invitations.started_at + make_interval(hours => ?) > now()`, callerID, invitationID, expiryHours).Scan(&row)
	if result.Error != nil {
		return InviteeInvitation{}, result.Error
	}
	if result.RowsAffected == 0 {
		return InviteeInvitation{}, ErrInvitationNotFound
	}
	if !row.EmailMatches {
		return InviteeInvitation{}, ErrInvitationAccountMismatch
	}
	return row.InviteeInvitation, nil
}

type Getter interface {
	GetForInvitee(context.Context, string, string) (InviteeInvitation, error)
}

func Get(invitations Getter) gin.HandlerFunc {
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
		invitation, err := invitations.GetForInvitee(c.Request.Context(), c.GetString("user_id"), id.String())
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrInvitationAccountMismatch):
			middleware.Error(c, http.StatusForbidden, "INVITATION_ACCOUNT_MISMATCH", "This invitation was sent to a different email address.")
		case errors.Is(err, ErrInvitationNotFound):
			middleware.Error(c, http.StatusNotFound, "INVITATION_NOT_FOUND", "The invitation was not found.")
		case err != nil:
			slog.ErrorContext(c.Request.Context(), "invitation read failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The invitation could not be loaded. Try again later.")
		default:
			c.JSON(http.StatusOK, invitation)
		}
	}
}
