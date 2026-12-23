package inbox

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/brojyf/keysy/api/internal/invitation"
	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
)

type Invitations interface {
	ListForInvitee(context.Context, string) ([]invitation.InviteeInvitation, error)
}

type item struct {
	Type       string                       `json:"type"`
	Invitation invitation.InviteeInvitation `json:"invitation"`
}

func List(invitations Invitations) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
			middleware.Error(c, http.StatusBadRequest, "INVALID_REQUEST", "Remove the query string and request body, then try again.")
			return
		}
		found, err := invitations.ListForInvitee(c.Request.Context(), c.GetString("user_id"))
		if c.Request.Context().Err() != nil {
			return
		}
		if err != nil {
			slog.ErrorContext(c.Request.Context(), "inbox list failed", "error", err)
			middleware.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Your inbox could not be loaded. Try again later.")
			return
		}
		response := make([]item, 0, len(found))
		for _, inv := range found {
			response = append(response, item{Type: "invitation", Invitation: inv})
		}
		c.JSON(http.StatusOK, response)
	}
}
