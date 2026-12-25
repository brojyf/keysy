package credential

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

const (
	production = "https://api.keysy.net"
	local      = "http://localhost:8081"
)

var errNoKeyring = errors.New("no system credential store")

func newStore(t *testing.T) Store {
	t.Helper()
	keyring.MockInit()
	t.Cleanup(keyring.MockRestore)
	return Store{Path: filepath.Join(t.TempDir(), "keysy", "credentials.json"), Stderr: t.Output()}
}

func save(t *testing.T, s Store, apiURL, token string, wantInFile bool) {
	t.Helper()
	systemStoreErr, err := s.Save(apiURL, token)
	if err != nil || (systemStoreErr != nil) != wantInFile {
		t.Fatalf("Save = %v, %v; want in file %v", systemStoreErr, err, wantInFile)
	}
}

func wantToken(t *testing.T, s Store, apiURL, want string) {
	t.Helper()
	if got, err := s.Load(apiURL); err != nil || got != want {
		t.Fatalf("Load = %q, %v; want %q, nil", got, err, want)
	}
}

func wantNotSignedIn(t *testing.T, s Store, apiURL string) {
	t.Helper()
	if got, err := s.Load(apiURL); got != "" || !errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("Load = %q, %v; want ErrNotSignedIn", got, err)
	}
}

func wantNoFile(t *testing.T, s Store) {
	t.Helper()
	if _, err := os.Stat(s.Path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Stat = %v, want no file", err)
	}
}

func TestStore(t *testing.T) {
	for _, inFile := range []bool{false, true} {
		name := "system store"
		if inFile {
			name = "file"
		}
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			if inFile {
				keyring.MockInitWithError(errNoKeyring)
			}
			wantNotSignedIn(t, s, production)
			save(t, s, production, "old", inFile)
			save(t, s, production, "new", inFile)
			save(t, s, local, "local", inFile)
			wantToken(t, s, production, "new")
			wantToken(t, s, local, "local")
			if !inFile {
				wantNoFile(t, s)
			}
			for _, apiURL := range []string{production, local} {
				if _, err := s.Delete(apiURL); err != nil {
					t.Fatal(err)
				}
				wantNotSignedIn(t, s, apiURL)
			}
			wantNoFile(t, s)
		})
	}
}

func TestFileIsPrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX file modes")
	}
	s := newStore(t)
	keyring.MockInitWithError(errNoKeyring)
	save(t, s, production, "token", true)
	for path, want := range map[string]fs.FileMode{s.Path: 0o600, filepath.Dir(s.Path): 0o700} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("mode of %s = %o, want %o", path, got, want)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(s.Path))
	if err != nil || len(entries) != 1 {
		t.Errorf("directory has %d entries, %v; want only the credentials file", len(entries), err)
	}
}

func TestSaveWhileOtherCommandsRead(t *testing.T) {
	s := newStore(t)
	keyring.MockInitWithError(errNoKeyring)
	save(t, s, production, "token", true)
	stop := make(chan struct{})
	var readers sync.WaitGroup
	defer func() {
		close(stop)
		readers.Wait()
	}()
	for range 4 {
		readers.Go(func() {
			for {
				select {
				case <-stop:
					return
				case <-time.After(time.Millisecond):
				}
				if token, err := s.Load(production); err != nil || token != "token" {
					t.Errorf("Load = %q, %v", token, err)
				}
			}
		})
	}
	for range 100 {
		save(t, s, production, "token", true)
	}
}

func TestSystemStoreReplacesFile(t *testing.T) {
	s := newStore(t)
	keyring.MockInitWithError(errNoKeyring)
	save(t, s, production, "from file", true)
	keyring.MockInit()
	save(t, s, production, "from system store", false)
	wantNoFile(t, s)
	wantToken(t, s, production, "from system store")
}

func TestSystemStoreGivesNoAnswer(t *testing.T) {
	s := newStore(t)
	keyring.MockInitWithError(ErrNoAnswer)
	if _, err := s.Load(production); !errors.Is(err, ErrNoAnswer) || errors.Is(err, ErrNotSignedIn) {
		t.Fatalf("Load error = %v, want only ErrNoAnswer", err)
	}
	keyring.MockInit()
	s.NoAnswer = true
	if systemStoreErr, err := s.Save(production, "token"); err != nil || !errors.Is(systemStoreErr, ErrNoAnswer) {
		t.Fatalf("Save = %v, %v; want ErrNoAnswer, nil", systemStoreErr, err)
	}
	if _, err := keyring.Get(service, production); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatalf("Get = %v, want no token in the system store", err)
	}
	wantToken(t, s, production, "token")
}

func TestDamagedFile(t *testing.T) {
	s := newStore(t)
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path, []byte("secret-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "read the token: " + s.Path + " is not valid; delete it and sign in again"
	if _, err := s.Load(production); err == nil || err.Error() != want {
		t.Fatalf("Load error = %v, want %q", err, want)
	}
}

func TestDeleteReportsSystemStoreFailure(t *testing.T) {
	s := newStore(t)
	keyring.MockInitWithError(errNoKeyring)
	if _, err := s.Delete(production); !errors.Is(err, errNoKeyring) {
		t.Fatalf("Delete error = %v, want the system store error", err)
	}
	save(t, s, production, "token", true)
	if systemStoreErr, err := s.Delete(production); err != nil || !errors.Is(systemStoreErr, errNoKeyring) {
		t.Fatalf("Delete = %v, %v; want the system store error, nil", systemStoreErr, err)
	}
}
