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

func validate(values url.Values) (url.Values, string) {
	allowed := map[string]bool{"actor": true, "action": true, "q": true, "from": true, "to": true, "after": true}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !allowed[k] {
			return nil, "Use only the actor, action, q, from, to, and after parameters."
		}
	}
	for _, k := range keys {
		if len(values[k]) != 1 {
			return nil, "Give each parameter at most once."
		}
	}
	for _, k := range keys {
		if values.Get(k) == "" {
			return nil, "Use a value for " + k + "."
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
				return nil, message
			}
		}
	}
	if v := values.Get("action"); v != "" {
		switch v {
		case "member_joined", "member_left", "member_removed", "member_role_changed", "owner_transferred", "secrets_updated":
		default:
			return nil, "Use a valid action."
		}
	}
	normalized := url.Values{}
	for k, v := range values {
		normalized[k] = append([]string(nil), v...)
	}
	times := map[string]time.Time{}
	for _, k := range []string{"from", "to"} {
		if v := values.Get(k); v != "" {
			parsed, err := time.Parse(time.RFC3339Nano, v)
			if err != nil {
				return nil, "Use an RFC 3339 time for " + k + "."
			}
			times[k] = parsed
			normalized.Set(k, parsed.UTC().Format(time.RFC3339Nano))
		}
	}
	if from, ok := times["from"]; ok {
		if to, ok := times["to"]; ok && !from.Before(to) {
			return nil, "Use a from time before the to time."
		}
	}
	if v := values.Get("after"); v != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(v)
		parts := strings.Split(string(decoded), "|")
		if err != nil || len(parts) != 2 {
			return nil, "Use a cursor from a previous response."
		}
		if _, err = time.Parse(time.RFC3339Nano, parts[0]); err != nil {
			return nil, "Use a cursor from a previous response."
		}
		if _, err = uuid.Parse(parts[1]); err != nil {
			return nil, "Use a cursor from a previous response."
		}
	}
	return normalized, ""
}
