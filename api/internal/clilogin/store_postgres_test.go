package clilogin

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/org"
	"github.com/brojyf/keysy/api/internal/pgtest"
	"github.com/brojyf/keysy/api/internal/profile"
	"gorm.io/gorm"
)

const (
	user  = "10000000-0000-0000-0000-000000000001"
	other = "10000000-0000-0000-0000-000000000002"
)

var verifier = strings.Repeat("v", 43)

func openStore(t *testing.T) (Store, *gorm.DB) {
	t.Helper()
	db := pgtest.Open(t)
	run(t, db, `INSERT INTO auth.users (id, email) VALUES (?, 'sam@example.com'), (?, 'other@example.com')`, user, other)
	return Store{DB: db, CodeKey: NewCodeKey([]byte(strings.Repeat("k", 32)))}, db
}

func run(t *testing.T, db *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := db.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, db *gorm.DB, table string) (n int64) {
	t.Helper()
	if err := db.Raw("SELECT count(*) FROM public." + table).Scan(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func authorize(t *testing.T, s Store) string {
	t.Helper()
	result, err := s.Authorize(context.Background(), user, challengeOf(verifier))
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(result.ExpiresAt); left < 9*time.Minute || left > 11*time.Minute {
		t.Fatalf("login expires in %v, want 10 minutes", left)
	}
	return result.Code
}

func signIn(t *testing.T, s Store) string {
	t.Helper()
	token, err := s.Exchange(context.Background(), verifier, authorize(t, s), "laptop")
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestExchangePostgres(t *testing.T) {
	ctx := context.Background()
	t.Run("returns a token once", func(t *testing.T) {
		s, db := openStore(t)
		code := authorize(t, s)
		typed := strings.ToLower(strings.ReplaceAll(code, "-", " "))
		token, err := s.Exchange(ctx, verifier, typed, "laptop")
		if err != nil || !strings.HasPrefix(token, tokenPrefix) || len(token) != len(tokenPrefix)+43 {
			t.Fatalf("token length %d, error %v", len(token), err)
		}
		if _, err := s.Exchange(ctx, verifier, code, "laptop"); !errors.Is(err, ErrLoginNotFound) {
			t.Fatalf("second exchange error = %v", err)
		}
		found, ok, err := s.FindCLIToken(ctx, token)
		if err != nil || !ok || found.UserID != user || found.Email != "sam@example.com" || found.ID == "" {
			t.Fatalf("found = %+v, %v, %v", found, ok, err)
		}
		var plain int64
		if err := db.Raw("SELECT count(*) FROM public.cli_tokens WHERE position(convert_to(?, 'UTF8') IN token_hash) > 0", token).Scan(&plain).Error; err != nil || plain != 0 {
			t.Fatalf("stored plain tokens = %d, %v", plain, err)
		}
	})
	t.Run("needs the verifier", func(t *testing.T) {
		s, _ := openStore(t)
		code := authorize(t, s)
		if _, err := s.Exchange(ctx, strings.Repeat("x", 43), code, "laptop"); !errors.Is(err, ErrLoginNotFound) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("locks after five wrong codes", func(t *testing.T) {
		s, db := openStore(t)
		code := authorize(t, s)
		for range MaxFailedAttempts {
			if _, err := s.Exchange(ctx, verifier, "AAAA-AAAA", "laptop"); !errors.Is(err, ErrWrongCode) {
				t.Fatalf("error = %v", err)
			}
		}
		if _, err := s.Exchange(ctx, verifier, code, "laptop"); !errors.Is(err, ErrLoginNotFound) {
			t.Fatalf("right code after the limit: %v", err)
		}
		if _, err := s.Authorize(ctx, user, challengeOf(verifier)); !errors.Is(err, ErrLoginUsed) {
			t.Fatalf("a second Authorize must not reset the limit: %v", err)
		}
		if n := count(t, db, "cli_tokens"); n != 0 {
			t.Fatalf("tokens = %d", n)
		}
	})
	t.Run("rejects an expired login", func(t *testing.T) {
		s, db := openStore(t)
		code := authorize(t, s)
		run(t, db, "UPDATE public.cli_login_requests SET expires_at = now()")
		if _, err := s.Exchange(ctx, verifier, code, "laptop"); !errors.Is(err, ErrLoginNotFound) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("gives one token to concurrent requests", func(t *testing.T) {
		s, db := openStore(t)
		code := authorize(t, s)
		errs := make([]error, 8)
		var wait sync.WaitGroup
		for i := range errs {
			wait.Go(func() { _, errs[i] = s.Exchange(ctx, verifier, code, "laptop") })
		}
		wait.Wait()
		succeeded := 0
		for _, err := range errs {
			if err == nil {
				succeeded++
			} else if !errors.Is(err, ErrLoginNotFound) {
				t.Errorf("error = %v", err)
			}
		}
		if n := count(t, db, "cli_tokens"); succeeded != 1 || n != 1 {
			t.Fatalf("successes = %d, tokens = %d", succeeded, n)
		}
	})
}

func TestAccountDeletionPostgres(t *testing.T) {
	ctx := context.Background()
	s, db := openStore(t)
	token := signIn(t, s)
	code := authorize(t, s)
	if err := (profile.Store{DB: db}).ScheduleDeletion(ctx, user); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.FindCLIToken(ctx, token); ok || err != nil {
		t.Fatalf("token still works: %v, %v", ok, err)
	}
	if _, err := s.Exchange(ctx, verifier, code, "laptop"); !errors.Is(err, ErrLoginNotFound) {
		t.Fatalf("exchange error = %v", err)
	}
	if _, err := s.Authorize(ctx, user, challengeOf(verifier)); !errors.Is(err, org.ErrAccountDeleting) {
		t.Fatalf("authorize error = %v", err)
	}
}

func TestFindCLITokenPostgres(t *testing.T) {
	ctx := context.Background()
	s, db := openStore(t)
	token := signIn(t, s)
	for _, test := range []struct {
		name, lastUsed string
		ok, updated    bool
	}{
		{"recent use writes nothing", "59 minutes", true, false},
		{"older use is recorded", "29 days", true, true},
		{"idle token is rejected", "30 days", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			run(t, db, "UPDATE public.cli_tokens SET last_used_at = now() - ?::interval", test.lastUsed)
			_, ok, err := s.FindCLIToken(ctx, token)
			var updated bool
			if scanErr := db.Raw("SELECT last_used_at > now() - interval '1 minute' FROM public.cli_tokens").Scan(&updated).Error; scanErr != nil {
				t.Fatal(scanErr)
			}
			if err != nil || ok != test.ok || updated != test.updated {
				t.Fatalf("ok = %v, updated = %v, error = %v", ok, updated, err)
			}
		})
	}
	if _, ok, err := s.FindCLIToken(ctx, token+"x"); ok || err != nil {
		t.Fatalf("unknown token: %v, %v", ok, err)
	}
}
