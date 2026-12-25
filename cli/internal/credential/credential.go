package credential

import (
	"errors"
	"fmt"
	"io"

	"github.com/zalando/go-keyring"
)

const service = "keysy"

var ErrNotSignedIn = errors.New("not signed in")

type Store struct {
	Path     string
	Stderr   io.Writer
	NoAnswer bool
}

func (s Store) Save(apiURL, token string) (systemStoreErr, err error) {
	systemStoreErr = s.waitForSystemStore(func() error { return keyring.Set(service, apiURL, token) })
	if errors.Is(systemStoreErr, keyring.ErrSetDataTooBig) {
		systemStoreErr = errors.New("it is too large")
	}
	if systemStoreErr != nil {
		if err := s.saveToFile(apiURL, token); err != nil {
			return nil, fmt.Errorf("store the token: %w", errors.Join(systemStoreErr, err))
		}
		return systemStoreErr, nil
	}
	if _, err := s.deleteFromFile(apiURL); err != nil {
		return nil, fmt.Errorf("remove the old token: %w", err)
	}
	return nil, nil
}

func (s Store) Load(apiURL string) (string, error) {
	tokens, err := s.readFile()
	if err != nil {
		return "", fmt.Errorf("read the token: %w", err)
	}
	if token := tokens[apiURL]; token != "" {
		return token, nil
	}
	var token string
	err = s.waitForSystemStore(func() (err error) {
		token, err = keyring.Get(service, apiURL)
		return err
	})
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrNotSignedIn
	}
	if errors.Is(err, ErrNoAnswer) {
		return "", fmt.Errorf("read the token: the system credential store gave %w; unlock it and try again", err)
	}
	if err != nil {
		return "", fmt.Errorf("%w (system credential store: %v)", ErrNotSignedIn, err)
	}
	return token, nil
}

func (s Store) Delete(apiURL string) (systemStoreErr, err error) {
	inFile, err := s.deleteFromFile(apiURL)
	if err != nil {
		return nil, fmt.Errorf("remove the token: %w", err)
	}
	systemStoreErr = s.waitForSystemStore(func() error { return keyring.Delete(service, apiURL) })
	switch {
	case systemStoreErr == nil || errors.Is(systemStoreErr, keyring.ErrNotFound):
		return nil, nil
	case inFile:
		return systemStoreErr, nil
	default:
		return nil, fmt.Errorf("remove the token: %w", systemStoreErr)
	}
}
