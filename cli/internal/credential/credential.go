package credential

import (
	"errors"
	"fmt"

	"github.com/zalando/go-keyring"
)

const service = "keysy"

var ErrNotSignedIn = errors.New("not signed in")

type Store struct {
	Path string
}

func (s Store) Save(apiURL, token string) (inFile bool, err error) {
	if err := keyring.Set(service, apiURL, token); err != nil {
		if fileErr := s.saveToFile(apiURL, token); fileErr != nil {
			return false, fmt.Errorf("store the token: %w", errors.Join(err, fileErr))
		}
		return true, nil
	}
	if _, err := s.deleteFromFile(apiURL); err != nil {
		return false, fmt.Errorf("remove the old token: %w", err)
	}
	return false, nil
}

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

func (s Store) Delete(apiURL string) error {
	inFile, err := s.deleteFromFile(apiURL)
	if err != nil {
		return fmt.Errorf("remove the token: %w", err)
	}
	err = keyring.Delete(service, apiURL)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) && !inFile {
		return fmt.Errorf("remove the token: %w", err)
	}
	return nil
}
