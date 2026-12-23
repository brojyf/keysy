package member

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Members interface {
	List(context.Context, string, string) ([]Member, error)
	Remove(context.Context, string, string, string) error
	Leave(context.Context, string, string) error
}

func List(members Members) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, err := uuid.Parse(c.Param("orgId"))
		if err != nil || c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid organization ID without a query string or request body.")
			return
		}
		list, err := members.List(c.Request.Context(), c.GetString("user_id"), orgID.String())
		if c.Request.Context().Err() != nil {
			return
		}
		if err != nil {
			slog.ErrorContext(c.Request.Context(), "members list failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The members could not be loaded. Try again later.")
			return
		}
		// The caller is always a member, so an empty list means the org is not visible.
		if len(list) == 0 {
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
			return
		}
		c.JSON(http.StatusOK, list)
	}
}

func Remove(members Members) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, orgErr := uuid.Parse(c.Param("orgId"))
		userID, userErr := uuid.Parse(c.Param("userId"))
		if orgErr != nil || userErr != nil || c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use valid organization and user IDs without a query string or request body.")
			return
		}
		err := members.Remove(c.Request.Context(), c.GetString("user_id"), orgID.String(), userID.String())
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrRemoveForbidden):
			middleware.Error(c, http.StatusForbidden, "MEMBER_REMOVE_FORBIDDEN", "You cannot remove this member.")
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrMemberNotFound):
			middleware.Error(c, http.StatusNotFound, "MEMBER_NOT_FOUND", "The member was not found.")
		case err != nil:
			slog.ErrorContext(c.Request.Context(), "member remove failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The member could not be removed. Try again later.")
		default:
			c.Status(http.StatusNoContent)
		}
	}
}

type RoleChanger interface {
	ChangeRole(ctx context.Context, callerID, orgID, targetID, role string) (Member, error)
}

func ChangeRole(members RoleChanger) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, orgErr := uuid.Parse(c.Param("orgId"))
		userID, userErr := uuid.Parse(c.Param("userId"))
		if orgErr != nil || userErr != nil || c.Request.URL.RawQuery != "" {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use valid organization and user IDs without a query string.")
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
		changed, err := members.ChangeRole(c.Request.Context(), c.GetString("user_id"), orgID.String(), userID.String(), role)
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrMemberNotFound):
			middleware.Error(c, http.StatusNotFound, "MEMBER_NOT_FOUND", "The member was not found.")
		case errors.Is(err, ErrRoleForbidden):
			middleware.Error(c, http.StatusForbidden, "MEMBER_ROLE_FORBIDDEN", "Only the owner can change an admin's or developer's role.")
		case errors.Is(err, ErrMemberDeleting):
			middleware.Error(c, http.StatusConflict, "MEMBER_DELETING", "This member's account is being deleted. You can only remove them.")
		case err != nil:
			slog.ErrorContext(c.Request.Context(), "member role change failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The member's role could not be changed. Try again later.")
		default:
			c.JSON(http.StatusOK, changed)
		}
	}
}

func Leave(members Members) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, err := uuid.Parse(c.Param("orgId"))
		if err != nil || c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid organization ID without a query string or request body.")
			return
		}
		err = members.Leave(c.Request.Context(), c.GetString("user_id"), orgID.String())
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrOwnerCannotLeave):
			middleware.Error(c, http.StatusConflict, "ORG_OWNER", "Transfer the Owner role or delete the organization, then try again.")
		case err != nil:
			slog.ErrorContext(c.Request.Context(), "org leave failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "You could not leave the organization. Try again later.")
		default:
			c.Status(http.StatusNoContent)
		}
	}
}

type OwnershipTransferrer interface {
	TransferOwnership(ctx context.Context, callerID, orgID, targetID string) error
}

func TransferOwnership(members OwnershipTransferrer) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		orgID, err := uuid.Parse(c.Param("orgId"))
		if err != nil || c.Request.URL.RawQuery != "" {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Use a valid organization ID without a query string.")
			return
		}
		fields, ok := middleware.ReadJSONFields(c, 1)
		if !ok {
			return
		}
		raw, ok := fields["userId"]
		var userID string
		if !ok || json.Unmarshal(raw, &userID) != nil {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Check your request body and try again.")
			return
		}
		target, err := uuid.Parse(userID)
		if err != nil {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Check your request body and try again.")
			return
		}
		err = members.TransferOwnership(c.Request.Context(), c.GetString("user_id"), orgID.String(), target.String())
		if c.Request.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, ErrOrgNotFound):
			middleware.Error(c, http.StatusNotFound, "ORG_NOT_FOUND", "The organization was not found.")
		case errors.Is(err, ErrMemberNotFound):
			middleware.Error(c, http.StatusNotFound, "MEMBER_NOT_FOUND", "The member was not found.")
		case errors.Is(err, ErrTransferForbidden):
			middleware.Error(c, http.StatusForbidden, "OWNER_TRANSFER_FORBIDDEN", "Only the owner can transfer the Owner role to another member.")
		case errors.Is(err, ErrMemberDeleting):
			middleware.Error(c, http.StatusConflict, "MEMBER_DELETING", "This member's account is being deleted. You can only remove them.")
		case err != nil:
			slog.ErrorContext(c.Request.Context(), "ownership transfer failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "The Owner role could not be transferred. Try again later.")
		default:
			c.Status(http.StatusNoContent)
		}
	}
}
