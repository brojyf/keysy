package auditlog

import (
	"encoding/base64"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

type filters struct {
	Actor, Action, Query string
	From, To             *time.Time
	After                *cursor
}

func validate(values url.Values) (filters, string) {
	var f filters
	allowed := map[string]bool{"actor": true, "action": true, "q": true, "from": true, "to": true, "after": true}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !allowed[k] {
			return f, "Use only the actor, action, q, from, to, and after parameters."
		}
	}
	for _, k := range keys {
		if len(values[k]) != 1 {
			return f, "Give each parameter at most once."
		}
	}
	for _, k := range keys {
		if values.Get(k) == "" {
			return f, "Use a value for " + k + "."
		}
	}
	for _, k := range []string{"actor", "q"} {
		if v, ok := values[k]; ok {
			s := v[0]
			limit, message := 255, "Use 1 to 255 characters for actor."
			if k == "q" {
				limit, message = 512, "Use 1 to 512 characters for q."
			}
			if !utf8.ValidString(s) || utf8.RuneCountInString(s) > limit || strings.IndexFunc(s, unicode.IsControl) >= 0 {
				return f, message
			}
		}
	}
	if v := values.Get("action"); v != "" {
		switch v {
		case "member_joined", "member_left", "member_removed", "member_role_changed", "owner_transferred", "secrets_read", "secrets_updated":
		default:
			return f, "Use a valid action."
		}
	}
	f.Actor, f.Action, f.Query = values.Get("actor"), values.Get("action"), values.Get("q")
	for _, item := range []struct {
		name   string
		target **time.Time
	}{{"from", &f.From}, {"to", &f.To}} {
		if v := values.Get(item.name); v != "" {
			parsed, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				return f, "Use an RFC 3339 time for " + item.name + "."
			}
			parsed = parsed.UTC()
			*item.target = &parsed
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

type cursor struct {
	OccurredAt time.Time
	ID         uuid.UUID
}

func encodeCursor(c cursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.OccurredAt.UTC().Format(time.RFC3339Nano) + "|" + c.ID.String()))
}

func decodeCursor(value string) (*cursor, bool) {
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
	return &cursor{OccurredAt: at.UTC(), ID: id}, true
}
