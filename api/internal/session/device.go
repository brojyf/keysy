package session

import "github.com/mileusna/useragent"

func deviceName(userAgent string) string {
	parsed := useragent.Parse(userAgent)
	if parsed.Bot || parsed.Name == "" || parsed.OS == "" {
		return "Unknown device"
	}
	return parsed.Name + " on " + parsed.OS
}
