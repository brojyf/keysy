// Package config reads kms's settings from the environment.
package config

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

type Config struct {
	KEK         []byte
	KEKPrevious []byte // nil when KEK_PREVIOUS is not set
}

// Load fails when KEK is missing or not base64. kek.New checks the key length.
// Error messages name the variable but never include its value.
func Load() (Config, error) {
	var c Config
	var err error
	if c.KEK, err = decodeKey("KEK", true); err != nil {
		return c, err
	}
	if c.KEKPrevious, err = decodeKey("KEK_PREVIOUS", false); err != nil {
		return c, err
	}
	return c, nil
}

// decodeKey reads a standard base64 key, such as the output of `openssl rand -base64 32`.
func decodeKey(name string, required bool) ([]byte, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		if required {
			return nil, fmt.Errorf("%s is required", name)
		}
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil, fmt.Errorf("%s is not valid base64", name)
	}
	return key, nil
}
