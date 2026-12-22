// Package credential stores the CLI token. It uses the system credential store
// (macOS Keychain, Windows Credential Manager, or Linux Secret Service). If that
// store does not work, such as on a server, it uses a file that only the user can read.
package credential

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"
)

const service = "keysy"

// ErrNotSignedIn means there is no stored token.
var ErrNotSignedIn = errors.New("not signed in")

// Store holds one token for each API URL, so a local API does not replace the production token.
type Store struct {
	// Path is the fallback file. DefaultPath returns the usual location.
	Path string
}

// Save stores the token. inFile is true when the token went to the fallback
// file as plain text; the caller must then warn the user.
func (s Store) Save(apiURL, token string) (inFile bool, err error) {
	if err := keyring.Set(service, apiURL, token); err != nil {
		if fileErr := s.saveToFile(apiURL, token); fileErr != nil {
			return false, fmt.Errorf("store the token: %w", errors.Join(err, fileErr))
		}
		return true, nil
	}
	// Load reads the file first, so an old token in it would hide the new one.
	if _, err := s.deleteFromFile(apiURL); err != nil {
		return false, fmt.Errorf("remove the old token: %w", err)
	}
	return false, nil
}

// Load returns the token, or ErrNotSignedIn. It reads the file first, because
// Save leaves a token there only when the system store did not accept it.
func (s Store) Load(apiURL string) (string, error) {
	tokens, err := s.readFile()
	if err != nil {
		return "", fmt.Errorf("read the token: %w", err)
	}
	if token := tokens[apiURL]; token != "" {
		return token, nil
	}
	token, err := keyring.Get(service, apiURL)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotSignedIn
	}
	if err != nil {
		return "", fmt.Errorf("%w (system credential store: %v)", ErrNotSignedIn, err)
	}
	return token, nil
}

// Delete removes the token from both places. It succeeds when there is no token.
func (s Store) Delete(apiURL string) error {
	inFile, err := s.deleteFromFile(apiURL)
	if err != nil {
		return fmt.Errorf("remove the token: %w", err)
	}
	err = keyring.Delete(service, apiURL)
	// A token in the file means the system store does not work here, so its error is expected.
	if err != nil && !errors.Is(err, keyring.ErrNotFound) && !inFile {
		return fmt.Errorf("remove the token: %w", err)
	}
	return nil
}
