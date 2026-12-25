package session

import (
	"strings"

	"github.com/mileusna/useragent"
)

func describe(userAgent string) (client, device string) {
	if !strings.HasPrefix(userAgent, "keysy-cli/") {
		return "web", deviceName(userAgent)
	}
	_, system, _ := strings.Cut(userAgent, " ")
	switch system {
	case "(darwin)":
		return "cli", "macOS"
	case "(linux)":
		return "cli", "Linux"
	case "(windows)":
		return "cli", "Windows"
	}
	return "cli", "Unknown device"
}

func deviceName(userAgent string) string {
	parsed := useragent.Parse(userAgent)
	if parsed.Bot || parsed.Name == "" || parsed.OS == "" {
		return "Unknown device"
	}
	return parsed.Name + " on " + parsed.OS
}
