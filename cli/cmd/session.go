package cmd

import (
	"fmt"
	"os"

	"github.com/brojyf/keysy/cli/internal/api"
	"github.com/brojyf/keysy/cli/internal/credential"
)

func originFromEnv(name, fallback string) (string, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	origin, err := api.ParseOrigin(value)
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return origin, nil
}

// newClient returns a client without a token, and the store that holds tokens.
func newClient() (api.Client, credential.Store, error) {
	origin, err := originFromEnv("KEYSY_API_URL", "https://api.keysy.net")
	if err != nil {
		return api.Client{}, credential.Store{}, err
	}
	path, err := credential.DefaultPath()
	if err != nil {
		return api.Client{}, credential.Store{}, err
	}
	return api.Client{Origin: origin, UserAgent: "keysy-cli/" + version}, credential.Store{Path: path}, nil
}

// signedInClient returns credential.ErrNotSignedIn when there is no token.
func signedInClient() (api.Client, credential.Store, error) {
	client, store, err := newClient()
	if err != nil {
		return client, store, err
	}
	client.Token, err = store.Load(client.Origin)
	return client, store, err
}
