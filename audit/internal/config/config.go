// Package config reads audit's settings from the environment.
package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	KafkaBrokers                              []string
	KafkaUsername, KafkaPassword, KafkaCAFile string
	DatabaseURL                               string
	InternalKey                               string
}

// Load fails when any setting is missing, so audit never runs half-configured.
func Load() (Config, error) {
	c := Config{
		KafkaUsername: os.Getenv("AUDIT_KAFKA_USERNAME"),
		KafkaPassword: os.Getenv("AUDIT_KAFKA_PASSWORD"),
		KafkaCAFile:   os.Getenv("KAFKA_CA_FILE"),
		DatabaseURL:   os.Getenv("AUDIT_DATABASE_URL"),
		InternalKey:   os.Getenv("AUDIT_INTERNAL_KEY"),
	}
	for _, address := range strings.Split(os.Getenv("KAFKA_BROKERS"), ",") {
		if address = strings.TrimSpace(address); address != "" {
			c.KafkaBrokers = append(c.KafkaBrokers, address)
		}
	}
	if c.KafkaBrokers == nil {
		return c, fmt.Errorf("KAFKA_BROKERS is required")
	}
	for name, value := range map[string]string{
		"AUDIT_KAFKA_USERNAME": c.KafkaUsername,
		"AUDIT_KAFKA_PASSWORD": c.KafkaPassword,
		"KAFKA_CA_FILE":        c.KafkaCAFile,
		"AUDIT_DATABASE_URL":   c.DatabaseURL,
		"AUDIT_INTERNAL_KEY":   c.InternalKey,
	} {
		if strings.TrimSpace(value) == "" {
			return c, fmt.Errorf("%s is required", name)
		}
	}
	return c, nil
}
