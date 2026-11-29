package invitation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"unicode"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Invitations interface {
	List(context.Context, string, string) ([]Invitation, bool, error)
}

type Creator interface {
	Create(ctx context.Context, callerID, orgID, email, role string) (Invitation, error)
}

type Resender interface {
	Resend(ctx context.Context, callerID, orgID, invitationID string) error
}

type Canceller interface {
	Cancel(ctx context.Context, callerID, orgID, invitationID, status string) error
}

type RoleChanger interface {
	ChangeRole(ctx context.Context, callerID, orgID, invitationID, role string) (Invitation, error)
}

func List(invitations Invitations) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, err := uuid.Parse(c.Param("orgId"))
		if err != nil || c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid organization ID without a query string or request body.")
			return
		}
		list, visible, err := invitations.List(c.Request.Context(), c.GetString("user_id"), orgID.String())
		if c.Request.Context().Err() != nil {
			return
		}
		if err != nil {
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The invitations could not be loaded. Try again later.")
			return
		}
		if !visible {
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
			return
		}
		c.JSON(http.StatusOK, list)
	}
}

// readInvitation validates the request and returns the lowercase email and the role. It writes the error response itself.
func readInvitation(c *gin.Context) (string, string, bool) {
	if c.Request.URL.RawQuery != "" {
		middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Remove the query string and try again.")
		return "", "", false
	}
	fields, ok := middleware.ReadJSONFields(c, 2)
	if !ok {
		return "", "", false
	}
	var email, role string
	rawEmail, hasEmail := fields["email"]
	rawRole, hasRole := fields["role"]
	if !hasEmail || !hasRole || bytes.Equal(rawEmail, []byte("null")) || bytes.Equal(rawRole, []byte("null")) ||
		json.Unmarshal(rawEmail, &email) != nil || json.Unmarshal(rawRole, &role) != nil || role != "admin" && role != "developer" {
		middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Check your request body and try again.")
		return "", "", false
	}
	email = strings.TrimSpace(email)
	// Only ASCII is allowed, checked before lowercasing: Go and Postgres lowercase some other letters
	// differently, and Go lowercases İ to the ASCII i.
	nonASCII := strings.ContainsFunc(email, func(r rune) bool { return r > unicode.MaxASCII })
	email = strings.ToLower(email)
	// ParseAddress also accepts display names and comments, so the parsed address must equal the input.
	address, err := mail.ParseAddress(email)
	if len(email) > 254 || nonASCII || err != nil || address.Address != email {
		middleware.Error(c, http.StatusBadRequest, "INVALID_EMAIL", "Enter a valid email address.")
		return "", "", false
	}
	return email, role, true
}

func Create(invitations Creator) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, err := uuid.Parse(c.Param("orgId"))
		if err != nil {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid organization ID.")
			return
		}
		email, role, ok := readInvitation(c)
		if !ok {
			return
		}
		created, err := invitations.Create(c.Request.Context(), c.GetString("user_id"), orgID.String(), email, role)
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrForbidden):
			middleware.Error(c, http.StatusForbidden, "INVITATION_FORBIDDEN", "You cannot send this invitation.")
		case errors.Is(err, ErrAlreadyMember):
			middleware.Error(c, http.StatusConflict, "ALREADY_MEMBER", "This email address already belongs to a member.")
		case errors.Is(err, ErrInvitationExists):
			middleware.Error(c, http.StatusConflict, "INVITATION_EXISTS", "This email address already has a pending invitation.")
		case errors.Is(err, ErrLimitReached):
			middleware.Error(c, http.StatusTooManyRequests, "INVITATION_LIMIT_REACHED", fmt.Sprintf("Your organization reached its limit of %d invitation emails per 24 hours. Try again later.", windowSends))
		case err != nil:
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The invitation could not be sent. Try again later.")
		default:
			c.JSON(http.StatusCreated, created)
		}
	}
}

func ChangeRole(invitations RoleChanger) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, orgErr := uuid.Parse(c.Param("orgId"))
		invitationID, invitationErr := uuid.Parse(c.Param("invitationId"))
		if orgErr != nil || invitationErr != nil || c.Request.URL.RawQuery != "" {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use valid organization and invitation IDs without a query string.")
			return
		}
		fields, ok := middleware.ReadJSONFields(c, 1)
		if !ok {
			return
		}
		raw, ok := fields["role"]
		var role string
		if !ok || json.Unmarshal(raw, &role) != nil || role != "admin" && role != "developer" {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Check your request body and try again.")
			return
		}
		changed, err := invitations.ChangeRole(c.Request.Context(), c.GetString("user_id"), orgID.String(), invitationID.String(), role)
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrInvitationNotFound):
			middleware.Error(c, http.StatusNotFound, "INVITATION_NOT_FOUND", "The invitation was not found.")
		case errors.Is(err, ErrForbidden):
			middleware.Error(c, http.StatusForbidden, "INVITATION_FORBIDDEN", "Only the owner can change an invitation's role.")
		case err != nil:
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The invitation role could not be changed. Try again later.")
		default:
			c.JSON(http.StatusOK, changed)
		}
	}
}

func Resend(invitations Resender) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, orgErr := uuid.Parse(c.Param("orgId"))
		invitationID, invitationErr := uuid.Parse(c.Param("invitationId"))
		if orgErr != nil || invitationErr != nil || c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use valid organization and invitation IDs without a query string or request body.")
			return
		}
		err := invitations.Resend(c.Request.Context(), c.GetString("user_id"), orgID.String(), invitationID.String())
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrInvitationNotFound):
			middleware.Error(c, http.StatusNotFound, "INVITATION_NOT_FOUND", "The invitation was not found.")
		case errors.Is(err, ErrForbidden):
			middleware.Error(c, http.StatusForbidden, "INVITATION_FORBIDDEN", "You cannot resend this invitation.")
		case errors.Is(err, ErrInvitationExpired):
			middleware.Error(c, http.StatusConflict, "INVITATION_EXPIRED", "This invitation has expired. Invite the email address again to renew it.")
		case errors.Is(err, ErrResendTooSoon):
			middleware.Error(c, http.StatusTooManyRequests, "INVITATION_RESEND_TOO_SOON", "This invitation was sent less than 24 hours ago. Try again later.")
		case errors.Is(err, ErrLimitReached):
			middleware.Error(c, http.StatusTooManyRequests, "INVITATION_LIMIT_REACHED", fmt.Sprintf("Your organization reached its limit of %d invitation emails per 24 hours. Try again later.", windowSends))
		case err != nil:
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The invitation could not be sent. Try again later.")
		default:
			c.Status(http.StatusNoContent)
		}
	}
}

func Cancel(invitations Canceller) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, orgErr := uuid.Parse(c.Param("orgId"))
		invitationID, invitationErr := uuid.Parse(c.Param("invitationId"))
		// status is the status the caller saw; the store deletes only an invitation that still has it.
		query := c.Request.URL.Query()
		status := query.Get("status")
		if orgErr != nil || invitationErr != nil || len(query) != 1 || len(query["status"]) != 1 || status != "pending" && status != "expired" ||
			c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use valid organization and invitation IDs, a status of pending or expired, and no request body.")
			return
		}
		err := invitations.Cancel(c.Request.Context(), c.GetString("user_id"), orgID.String(), invitationID.String(), status)
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrInvitationNotFound):
			middleware.Error(c, http.StatusNotFound, "INVITATION_NOT_FOUND", "The invitation was not found.")
		case errors.Is(err, ErrForbidden):
			middleware.Error(c, http.StatusForbidden, "INVITATION_FORBIDDEN", "You cannot cancel this invitation.")
		case errors.Is(err, ErrInvitationChanged):
			middleware.Error(c, http.StatusConflict, "INVITATION_CHANGED", "The invitation status changed. Check the invitation and try again.")
		case err != nil:
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The invitation could not be cancelled. Try again later.")
		default:
			c.Status(http.StatusNoContent)
		}
	}
}
