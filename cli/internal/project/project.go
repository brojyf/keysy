// Package project reads and writes .keysy.json, which links a directory to a Keysy folder.
// The file has no secrets, so it can be committed.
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
	OrgID  string `json:"orgId"`
	Folder string `json:"folder"`
}

// Find reads the file from dir or its nearest parent that has one.
func Find(dir string) (Config, error) {
	for {
		path := filepath.Join(dir, FileName)
		content, err := os.ReadFile(path)
		if err == nil {
			var config Config
			if json.Unmarshal(content, &config) != nil || config.OrgID == "" || config.Folder == "" {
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
