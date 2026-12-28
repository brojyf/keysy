package auditlog

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/url"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type logStore interface {
	Role(context.Context, string, string) (string, error)
	ListEvents(context.Context, uuid.UUID, filters) (page, error)
}

type Handler struct {
	Store  logStore
	Logger *slog.Logger
}

type event struct {
	ID         string                     `json:"id"`
	OccurredAt string                     `json:"occurredAt"`
	Action     string                     `json:"action"`
	ActorEmail string                     `json:"actorEmail"`
	Target     *string                    `json:"target"`
	Details    map[string]json.RawMessage `json:"details"`
}
type page struct {
	Events      []event `json:"events"`
	Total       int     `json:"total"`
	TotalCapped bool    `json:"totalCapped"`
	NextCursor  *string `json:"nextCursor"`
}

func (h Handler) List(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	org, err := uuid.Parse(c.Param("orgId"))
	if err != nil {
		middleware.Error(c, 400, "INVALID_REQUEST", "Use a valid organization ID.")
		return
	}
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		middleware.Error(c, 400, "INVALID_REQUEST", "Use only the actor, action, q, from, to, and after parameters.")
		return
	}
	filters, message := validate(values)
	if message != "" {
		middleware.Error(c, 400, "INVALID_REQUEST", message)
		return
	}
	if c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
		middleware.Error(c, 400, "INVALID_REQUEST", "Send no request body.")
		return
	}
	ctx := c.Request.Context()
	logger := h.Logger
	if logger == nil {
		logger = slog.Default()
	}
	role, err := h.Store.Role(ctx, c.GetString("user_id"), org.String())
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		logger.ErrorContext(ctx, "audit role lookup failed", "error", err)
		middleware.Error(c, 500, "INTERNAL_ERROR", "The audit log could not be loaded. Try again later.")
		return
	}
	if role == "" {
		middleware.Error(c, 404, "ORG_NOT_FOUND", "The organization was not found.")
		return
	}
	if role == "developer" {
		c.JSON(200, page{Events: []event{}})
		return
	}
	if role != "owner" && role != "admin" {
		middleware.Error(c, 404, "ORG_NOT_FOUND", "The organization was not found.")
		return
	}
	result, err := h.Store.ListEvents(ctx, org, filters)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		logger.ErrorContext(ctx, "audit log query failed", "error", err)
		middleware.Error(c, 500, "INTERNAL_ERROR", "The audit log could not be loaded. Try again later.")
		return
	}
	for i := range result.Events {
		result.Events[i].Details = mapDetails(result.Events[i].Action, result.Events[i].Details)
	}
	c.JSON(200, result)
}

func mapDetails(action string, raw map[string]json.RawMessage) map[string]json.RawMessage {
	keys := map[string]string{}
	switch action {
	case "member_joined":
		keys = map[string]string{"role": "role"}
	case "member_left":
		keys = map[string]string{"role": "role", "account_deleted": "accountDeleted"}
	case "member_removed", "member_role_changed":
		keys = map[string]string{"role": "role"}
	case "secrets_updated":
		keys = map[string]string{"added": "added", "changed": "changed", "renamed": "renamed", "deleted": "deleted"}
	case "secret_moved":
		keys = map[string]string{"keys": "keys", "to": "to"}
	}
	result := map[string]json.RawMessage{}
	for source, target := range keys {
		if value, ok := raw[source]; ok {
			result[target] = value
		}
	}
	return result
}
