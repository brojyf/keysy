package config

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)

type Config struct {
	KEK         []byte
	InternalKey string
}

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
