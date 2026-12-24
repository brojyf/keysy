// Package config reads notify's settings from the environment.
package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	DatabaseURL, ResendAPIKey string
}

// Load fails when any setting is missing, so notify never runs half-configured.
func Load() (Config, error) {
	c := Config{
		DatabaseURL:  os.Getenv("NOTIFY_DATABASE_URL"),
		ResendAPIKey: os.Getenv("RESEND_API_KEY"),
	}
	for name, value := range map[string]string{
		"NOTIFY_DATABASE_URL": c.DatabaseURL,
		"RESEND_API_KEY":      c.ResendAPIKey,
	} {
		if strings.TrimSpace(value) == "" {
			return c, fmt.Errorf("%s is required", name)
		}
	}
	return c, nil
}
