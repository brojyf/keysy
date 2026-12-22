package auditlog

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestValidation(t *testing.T) {
	for _, tc := range []struct{ query, message string }{
		{"unknown=x", "Use only the actor, action, q, from, to, and after parameters."},
		{"q=a&q=b", "Give each parameter at most once."}, {"actor=", "Use a value for actor."},
		{"actor=%FF", "Use 1 to 255 characters for actor."}, {"q=%00", "Use 1 to 512 characters for q."},
		{"actor=" + strings.Repeat("界", 256), "Use 1 to 255 characters for actor."},
		{"q=" + strings.Repeat("界", 513), "Use 1 to 512 characters for q."},
		{"action=invalid", "Use a valid action."}, {"from=bad", "Use an RFC 3339 time for from."},
		{"to=bad", "Use an RFC 3339 time for to."}, {"from=2026-01-01T00:00:00Z&to=2026-01-01T00:00:00Z", "Use a from time before the to time."},
		{"after=bad", "Use a cursor from a previous response."},
	} {
		t.Run(tc.query, func(t *testing.T) {
			v, _ := url.ParseQuery(tc.query)
			_, got := validate(v)
			if got != tc.message {
				t.Fatalf("got %q want %q", got, tc.message)
			}
		})
	}
}

func TestValidationAcceptsEveryAction(t *testing.T) {
	for _, action := range []string{"member_joined", "member_left", "member_removed", "member_role_changed", "owner_transferred", "secrets_read", "secrets_updated"} {
		if _, message := validate(url.Values{"action": {action}}); message != "" {
			t.Errorf("%s: %q", action, message)
		}
	}
}

func TestCursorAndTextBounds(t *testing.T) {
	good := base64.RawURLEncoding.EncodeToString([]byte("2026-01-01T00:00:00Z|20000000-0000-0000-0000-000000000001"))
	for _, cursor := range []string{good, base64.RawURLEncoding.EncodeToString([]byte("bad|20000000-0000-0000-0000-000000000001")), base64.RawURLEncoding.EncodeToString([]byte("2026-01-01T00:00:00Z|bad")), base64.RawURLEncoding.EncodeToString([]byte("2026-01-01T00:00:00Z|20000000-0000-0000-0000-000000000001|extra"))} {
		_, message := validate(url.Values{"after": {cursor}})
		if (cursor == good) != (message == "") {
			t.Fatalf("cursor validation: %q", message)
		}
	}
	for _, name := range []string{"actor", "action", "q", "from", "to", "after"} {
		_, message := validate(url.Values{name: {""}})
		if message != "Use a value for "+name+"." {
			t.Fatalf("%s: %s", name, message)
		}
	}
	for _, name := range []string{"actor", "q"} {
		_, message := validate(url.Values{name: {strings.Repeat("界", 255)}})
		if message != "" {
			t.Fatalf("%s: %s", name, message)
		}
	}
	if _, message := validate(url.Values{"q": {strings.Repeat("界", 512)}}); message != "" {
		t.Fatalf("q: %s", message)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, 1, 1, 1, 0, 0, 123, time.FixedZone("offset", 3600))
	id := uuid.MustParse(testOrg)
	value := encodeCursor(cursor{OccurredAt: at, ID: id})
	want := base64.RawURLEncoding.EncodeToString([]byte("2026-01-01T00:00:00.000000123Z|" + testOrg))
	if value != want {
		t.Fatalf("encoded cursor=%q, want %q", value, want)
	}
	got, ok := decodeCursor(value)
	if !ok || !got.OccurredAt.Equal(at) || got.OccurredAt.Location() != time.UTC || got.ID != id {
		t.Fatalf("cursor=%+v ok=%v", got, ok)
	}
}
