package dotenv

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

var plain = regexp.MustCompile(`^[A-Za-z0-9_./:@%+,=-]*$`)

func Format(values map[string]string) (string, error) {
	var out strings.Builder
	for _, key := range slices.Sorted(maps.Keys(values)) {
		quoted, ok := quote(values[key])
		if !ok {
			return "", fmt.Errorf("the value of %s cannot be written to a .env file safely; use `keysy run` instead", key)
		}
		out.WriteString(key + "=" + quoted + "\n")
	}
	return out.String(), nil
}

func quote(value string) (string, bool) {
	switch {
	case plain.MatchString(value):
		return value, true
	case strings.ContainsAny(value, "\r\x00"):
		return "", false
	case !strings.Contains(value, "'") && !strings.Contains(value, `\\`) && !strings.HasSuffix(value, `\`):
		return "'" + value + "'", true
	case !strings.ContainsAny(value, "\"\\$`"):
		return `"` + value + `"`, true
	default:
		return "", false
	}
}
