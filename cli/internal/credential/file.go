package credential

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// DefaultPath returns credentials.json in the user's configuration directory.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "keysy", "credentials.json"), nil
}

// readFile returns the tokens by API URL. A missing file has no tokens.
func (s Store) readFile() (map[string]string, error) {
	tokens := map[string]string{}
	content, err := os.ReadFile(s.Path)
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
	if tokens == nil { // The file holds JSON null.
		tokens = map[string]string{}
	}
	tokens[apiURL] = token
	return s.writeFile(tokens)
}

// deleteFromFile reports whether the file had a token for apiURL.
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
		return true, os.Remove(s.Path)
	}
	return true, s.writeFile(tokens)
}

// writeFile replaces the file in one step, so an interrupted write cannot damage it.
func (s Store) writeFile(tokens map[string]string) error {
	content, err := json.Marshal(tokens)
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// CreateTemp makes the file with mode 0600.
	temp, err := os.CreateTemp(dir, "credentials-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name()) // Fails harmlessly after the rename.
	_, writeErr := temp.Write(content)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), s.Path)
}
