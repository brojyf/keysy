package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/brojyf/keysy/cli/internal/api"
	"github.com/brojyf/keysy/cli/internal/credential"
	"github.com/gofrs/flock"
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

func newClient(stderr io.Writer) (api.Client, credential.Store, error) {
	if (os.Getenv("KEYSY_API_URL") == "") != (os.Getenv("KEYSY_AUTH_URL") == "") {
		return api.Client{}, credential.Store{}, errors.New("set both KEYSY_API_URL and KEYSY_AUTH_URL, or neither")
	}
	origin, err := originFromEnv("KEYSY_API_URL", "https://api.keysy.net")
	if err != nil {
		return api.Client{}, credential.Store{}, err
	}
	auth, err := originFromEnv("KEYSY_AUTH_URL", "https://auth.keysy.net")
	if err != nil {
		return api.Client{}, credential.Store{}, err
	}
	path, err := credential.DefaultPath()
	if err != nil {
		return api.Client{}, credential.Store{}, err
	}
	return api.Client{Origin: origin, AuthOrigin: auth, UserAgent: "keysy-cli/" + version + " (" + runtime.GOOS + ")"}, credential.Store{Path: path, Stderr: stderr}, nil
}

func signedInClient(ctx context.Context, stderr io.Writer) (api.Client, error) {
	client, store, err := newClient(stderr)
	if err != nil {
		return client, err
	}
	saved, err := loadSession(store, client.Origin)
	if err != nil {
		return client, err
	}
	if saved.fresh() {
		client.Token = saved.AccessToken
		return client, nil
	}
	unlock, err := lockSession(ctx, store)
	if err != nil {
		return client, err
	}
	defer unlock()
	client.Token, err = currentToken(ctx, client, store)
	return client, err
}

type savedSession struct {
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

func (s savedSession) fresh() bool { return time.Until(s.ExpiresAt) > time.Minute }

func loadSession(store credential.Store, origin string) (savedSession, error) {
	var saved savedSession
	content, err := store.Load(origin)
	if err == nil && json.Unmarshal([]byte(content), &saved) != nil {
		err = credential.ErrNotSignedIn
	}
	return saved, err
}

func saveSession(store credential.Store, origin string, s api.Session) error {
	content, err := json.Marshal(savedSession{s.AccessToken, s.RefreshToken, time.Now().Add(time.Duration(s.ExpiresIn) * time.Second)})
	if err != nil {
		return err
	}
	systemStoreErr, err := store.Save(origin, string(content))
	if systemStoreErr != nil {
		fmt.Fprintf(store.Stderr, "Warning: the system credential store did not save the sign-in: %v\nThe sign-in is in %s as plain text.\n", systemStoreErr, store.Path)
	}
	return err
}

func lockSession(ctx context.Context, store credential.Store) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(store.Path), 0o700); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(filepath.Dir(store.Path), "session.lock"), flock.SetPermissions(0o600))
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if _, err := lock.TryLockContext(ctx, 50*time.Millisecond); err != nil {
		return nil, fmt.Errorf("wait for another keysy command: %w", err)
	}
	return func() { _ = lock.Unlock() }, nil
}

func currentToken(ctx context.Context, client api.Client, store credential.Store) (string, error) {
	saved, err := loadSession(store, client.Origin)
	if err != nil {
		return "", err
	}
	if saved.fresh() {
		return saved.AccessToken, nil
	}
	session, err := client.Refresh(ctx, saved.RefreshToken)
	if err != nil {
		return "", err
	}
	return session.AccessToken, saveSession(store, client.Origin, session)
}
