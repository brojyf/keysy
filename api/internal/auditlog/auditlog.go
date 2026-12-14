package auditlog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/brojyf/keysy/api/internal/middleware"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Roles interface {
	Role(context.Context, string, string) (string, error)
}
type Handler struct {
	Roles    Roles
	AuditURL string
	AuditKey string
	Logger   *slog.Logger
	Client   *http.Client
	Timeout  time.Duration
}

// auditClient never follows a redirect: Go would send X-Internal-Key to the redirect target.
var auditClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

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
	values, message := validate(values)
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
	role, err := h.Roles.Role(ctx, c.GetString("user_id"), org.String())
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
	result, err := h.fetch(ctx, org.String(), values)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		var urlErr *url.Error
		for errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		logger.ErrorContext(ctx, "audit service request failed", "error", err)
		middleware.Error(c, 503, "AUDIT_UNAVAILABLE", "The audit log is unavailable right now. Try again later.")
		return
	}
	if result.Events == nil {
		result.Events = []event{}
	}
	for i := range result.Events {
		result.Events[i].Details = mapDetails(result.Events[i].Action, result.Events[i].Details)
	}
	c.JSON(200, result)
}

// fetch calls audit. Never log the URL: its query contains email addresses.
func (h Handler) fetch(ctx context.Context, orgID string, values url.Values) (page, error) {
	timeout := h.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	endpoint, err := url.Parse(h.AuditURL)
	if err != nil {
		return page{}, err
	}
	endpoint.Path = "/v0/orgs/" + orgID + "/events"
	endpoint.RawQuery = values.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return page{}, err
	}
	request.Header.Set("X-Internal-Key", h.AuditKey)
	client := h.Client
	if client == nil {
		client = auditClient
	}
	response, err := client.Do(request)
	if err != nil {
		return page{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return page{}, fmt.Errorf("audit returned status %d", response.StatusCode)
	}
	var result page
	decoder := json.NewDecoder(response.Body)
	if err := decoder.Decode(&result); err != nil {
		return page{}, err
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return page{}, errors.New("audit returned trailing data")
	}
	return result, nil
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
	}
	result := map[string]json.RawMessage{}
	for source, target := range keys {
		if value, ok := raw[source]; ok {
			result[target] = value
		}
	}
	return result
}
