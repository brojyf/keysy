package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const FileName = ".keysy.json"

var ErrNotFound = errors.New("no " + FileName + " in this directory or its parents")

type Config struct {
	OrgID     string `json:"orgId"`
	ServiceID string `json:"serviceId"`
}

func Find(dir string) (Config, error) {
	for {
		path := filepath.Join(dir, FileName)
		content, err := os.ReadFile(path)
		if err == nil {
			var config Config
			if json.Unmarshal(content, &config) != nil || config.OrgID == "" || config.ServiceID == "" {
				return Config{}, fmt.Errorf("%s is not valid; run `keysy init` again", path)
			}
			return config, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return Config{}, err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return Config{}, ErrNotFound
		}
		dir = parent
	}
}

func Save(dir string, config Config) error {
	content, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, FileName), append(content, '\n'), 0o644)
}
