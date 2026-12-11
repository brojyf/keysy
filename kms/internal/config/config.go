// Package config reads kms's settings from the environment.
package config

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

type Config struct {
	KEK []byte
	// InternalKey is the shared secret that api sends in X-Internal-Key.
	InternalKey string
}

// Load fails when KEK or KMS_INTERNAL_KEY is missing, or KEK is not base64.
// kek.New checks the key length.
// Error messages name the variable but never include its value.
func Load() (Config, error) {
	var c Config
	var err error
	if c.KEK, err = decodeKey("KEK"); err != nil {
		return c, err
	}
	if c.InternalKey = strings.TrimSpace(os.Getenv("KMS_INTERNAL_KEY")); c.InternalKey == "" {
		return c, fmt.Errorf("KMS_INTERNAL_KEY is required")
	}
	return c, nil
}

// decodeKey reads a standard base64 key, such as the output of `openssl rand -base64 32`.
func decodeKey(name string) ([]byte, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return nil, fmt.Errorf("%s is required", name)
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("%s is not valid base64", name)
	}
	return key, nil
}
