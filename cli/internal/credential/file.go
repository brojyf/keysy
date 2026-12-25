package credential

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "keysy", "credentials.json"), nil
}

func (s Store) readFile() (map[string]string, error) {
	tokens := map[string]string{}
	var content []byte
	err := retryWhileInUse(func() (err error) {
		content, err = os.ReadFile(s.Path)
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return tokens, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(content, &tokens); err != nil {
		return nil, fmt.Errorf("%s is not valid; delete it and sign in again", s.Path)
	}
	return tokens, nil
}

func (s Store) saveToFile(apiURL, token string) error {
	tokens, err := s.readFile()
	if err != nil {
		return err
	}
	if tokens == nil {
		tokens = map[string]string{}
	}
	tokens[apiURL] = token
	return s.writeFile(tokens)
}

func (s Store) deleteFromFile(apiURL string) (bool, error) {
	tokens, err := s.readFile()
	if err != nil {
		return false, err
	}
	if _, found := tokens[apiURL]; !found {
		return false, nil
	}
	delete(tokens, apiURL)
	if len(tokens) == 0 {
		return true, retryWhileInUse(func() error { return os.Remove(s.Path) })
	}
	return true, s.writeFile(tokens)
}

func (s Store) writeFile(tokens map[string]string) error {
	content, err := json.Marshal(tokens)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "credentials-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(content)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return retryWhileInUse(func() error { return os.Rename(temp.Name(), s.Path) })
}
