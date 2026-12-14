// Package events serves audit event queries.
package events

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/brojyf/keysy/audit/internal/store"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type Store interface {
	ListEvents(context.Context, store.Filters) (store.EventPage, error)
}
type Handler struct {
	Store  Store
	Logger *slog.Logger
	// Key is the shared secret that api sends in X-Internal-Key.
	Key string
}

func encodeCursor(c store.Cursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.OccurredAt.UTC().Format(time.RFC3339Nano) + "|" + c.EventID.String()))
}
func decodeCursor(value string) (*store.Cursor, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 2 {
		return nil, false
	}
	at, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return nil, false
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return nil, false
	}
	return &store.Cursor{OccurredAt: at.UTC(), EventID: id}, true
}

func validate(c *gin.Context) (store.Filters, string) {
	var f store.Filters
	var err error
	f.OrgID, err = uuid.Parse(c.Param("orgId"))
	if err != nil {
		return f, "Use a valid organization ID."
	}
	values, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		return f, "Use only the actor, action, q, from, to, and after parameters."
	}
	names := []string{"actor", "action", "q", "from", "to", "after"}
	allowed := map[string]bool{}
	for _, name := range names {
		allowed[name] = true
	}
	for name := range values {
		if !allowed[name] {
			return f, "Use only the actor, action, q, from, to, and after parameters."
		}
	}
	for _, name := range names {
		if len(values[name]) > 1 {
			return f, "Give each parameter at most once."
		}
	}
	for _, name := range names {
		if v, ok := values[name]; ok && v[0] == "" {
			return f, "Use a value for " + name + "."
		}
	}
	if c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
		return f, "Send no request body."
	}
	for _, name := range []string{"actor", "q"} {
		v := values.Get(name)
		if v == "" {
			continue
		}
		limit, message := 255, "Use 1 to 255 characters for actor."
		if name == "q" {
			limit, message = 512, "Use 1 to 512 characters for q."
		}
		if !utf8.ValidString(v) || utf8.RuneCountInString(v) > limit || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return f, message
		}
	}
	f.Actor, f.Query, f.Action = values.Get("actor"), values.Get("q"), values.Get("action")
	if f.Action != "" {
		switch f.Action {
		case "member_joined", "member_left", "member_removed", "member_role_changed", "owner_transferred", "secrets_updated":
		default:
			return f, "Use a valid action."
		}
	}
	for _, item := range []struct {
		name   string
		target **time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if v := values.Get(item.name); v != "" {
			t, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				return f, "Use an RFC 3339 time for " + item.name + "."
			}
			t = t.UTC()
			*item.target = &t
		}
	}
	if f.From != nil && f.To != nil && !f.From.Before(*f.To) {
		return f, "Use a from time before the to time."
	}
	if v := values.Get("after"); v != "" {
		var ok bool
		f.After, ok = decodeCursor(v)
		if !ok {
			return f, "Use a cursor from a previous response."
		}
	}
	return f, ""
}

func (h Handler) Get(c *gin.Context) {
	ctx := c.Request.Context()
	if ctx.Err() != nil {
		return
	}
	// An empty Key rejects every request, so a wiring mistake cannot open the endpoint.
	if h.Key == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Internal-Key")), []byte(h.Key)) != 1 {
		h.Logger.WarnContext(ctx, "audit events unauthorized", "status", http.StatusUnauthorized, "reason", "invalid internal key")
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"code": "UNAUTHORIZED", "message": "Use a valid internal key."}})
		return
	}
	f, message := validate(c)
	if message != "" {
		h.Logger.WarnContext(ctx, "audit events validation failed", "status", http.StatusBadRequest, "reason", message)
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "INVALID_REQUEST", "message": message}})
		return
	}
	page, err := h.Store.ListEvents(ctx, f)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		h.Logger.ErrorContext(ctx, "audit events query failed", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"code": "INTERNAL_ERROR", "message": "The audit events could not be loaded."}})
		return
	}
	if page.Events == nil {
		page.Events = []store.AuditEvent{}
	}
	var next *string
	if len(page.Events) > 10 {
		last := page.Events[9]
		cursor := encodeCursor(store.Cursor{OccurredAt: last.OccurredAt, EventID: last.EventID})
		next = &cursor
		page.Events = page.Events[:10]
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"events": page.Events, "total": page.Total, "totalCapped": page.TotalCapped, "nextCursor": next})
}
