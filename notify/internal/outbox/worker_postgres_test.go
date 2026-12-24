package outbox

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brojyf/keysy/notify/internal/resend"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	firstID  = "30000000-0000-0000-0000-000000000001"
	secondID = "30000000-0000-0000-0000-000000000002"
	payload  = `{"to": "alice@example.com", "template": {"id": "welcome", "variables": {"NAME": "Alice"}}}`
)

type fakeSender struct {
	send func(context.Context) error
	keys []string
	sent []resend.Email
}

func (s *fakeSender) Send(ctx context.Context, key string, email resend.Email) error {
	s.keys = append(s.keys, key)
	s.sent = append(s.sent, email)
	if s.send == nil {
		return nil
	}
	return s.send(ctx)
}

func failWith(err error) func(context.Context) error {
	return func(context.Context) error { return err }
}

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	url := os.Getenv("KEYSY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KEYSY_TEST_DATABASE_URL is not set; run .github/scripts/test-notify-postgres.sh")
	}
	db, err := gorm.Open(postgres.Open(url), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	exec(t, db, `TRUNCATE public.outbox`)
	return db
}

func exec(t *testing.T, db *gorm.DB, sql string, args ...any) {
	t.Helper()
	if err := db.Exec(sql, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func queue(t *testing.T, db *gorm.DB, eventID, payload string, age time.Duration, attempts int) {
	t.Helper()
	exec(t, db, `INSERT INTO public.outbox (event_id, type, payload, created_at, attempts, next_attempt_at)
		VALUES (?, 'email', CAST(? AS jsonb), clock_timestamp() - ? * interval '1 second', ?, clock_timestamp() - ? * interval '1 second')`,
		eventID, payload, age.Seconds(), attempts, age.Seconds())
}

type state struct {
	EventID       string
	Attempts      int
	Wait          float64
	Failed        bool
	FailureReason string
}

func states(t *testing.T, db *gorm.DB) []state {
	t.Helper()
	var rows []state
	if err := db.Raw(`SELECT event_id, attempts, extract(epoch FROM next_attempt_at - clock_timestamp()) AS wait,
		failed_at IS NOT NULL AS failed, coalesce(failure_reason, '') AS failure_reason
		FROM public.outbox ORDER BY event_id`).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func newWorker(db *gorm.DB, sender Sender) (Worker, *bytes.Buffer) {
	var logs bytes.Buffer
	return Worker{Store: Store{DB: db}, Sender: sender, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}, &logs
}

func TestDeliverNextPostgres(t *testing.T) {
	db := openDB(t)
	network := errors.New("dial alice@example.com")
	rejected := &resend.Error{Status: 422, Name: "validation_error"}
	for _, tc := range []struct {
		name, payload string
		age           time.Duration
		attempts      int
		sendErr       error
		sends         int
		wait          time.Duration
		reason, log   string
		remains       bool
	}{
		{"sent", payload, 0, 0, nil, 1, 0, "", "notify email sent", false},
		{"sent after retries", payload, 23 * time.Hour, 20, nil, 1, 0, "", "notify email sent", false},
		{"temporary failure", payload, 0, 0, network, 1, pollInterval, "", "notify email delayed", true},
		{"rejected", payload, 0, 0, rejected, 1, 0, "http_422_validation_error", "notify email failed", true},
		{"last attempt", payload, 23*time.Hour + 30*time.Minute, 20, network, 1, 0, "network", "notify email failed", true},
		{"expired", payload, 24*time.Hour + time.Second, 0, nil, 0, 0, "expired", "notify email failed", true},
		{"not an object", `"text"`, 0, 0, nil, 0, 0, "invalid_payload", "notify email failed", true},
		{"missing to", `{"template": {"id": "welcome"}}`, 0, 0, nil, 0, 0, "invalid_payload", "notify email failed", true},
		{"missing template", `{"to": "alice@example.com"}`, 0, 0, nil, 0, 0, "invalid_payload", "notify email failed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec(t, db, `TRUNCATE public.outbox`)
			queue(t, db, firstID, tc.payload, tc.age, tc.attempts)
			sender := &fakeSender{send: failWith(tc.sendErr)}
			worker, logs := newWorker(db, sender)
			if wait := worker.deliverNext(t.Context()); wait != tc.wait || len(sender.keys) != tc.sends {
				t.Fatalf("wait=%v sends=%d logs=%s", wait, len(sender.keys), logs)
			}
			if !strings.Contains(logs.String(), tc.log) || strings.Contains(logs.String(), "alice@example.com") {
				t.Fatalf("logs=%s", logs)
			}
			if tc.sends == 1 && (sender.keys[0] != firstID || sender.sent[0].To != "alice@example.com" || sender.sent[0].Template.ID != "welcome" || string(sender.sent[0].Template.Variables) != `{"NAME": "Alice"}`) {
				t.Fatalf("key=%s email=%+v", sender.keys[0], sender.sent[0])
			}
			rows := states(t, db)
			if !tc.remains {
				if len(rows) != 0 {
					t.Fatalf("rows=%+v", rows)
				}
				return
			}
			if len(rows) != 1 || rows[0].Attempts != tc.attempts+1 || rows[0].Failed != (tc.reason != "") || rows[0].FailureReason != tc.reason {
				t.Fatalf("rows=%+v", rows)
			}
			exec(t, db, `UPDATE public.outbox SET next_attempt_at = clock_timestamp() WHERE failed_at IS NOT NULL`)
			if worker.deliverNext(t.Context()) != pollInterval || len(sender.keys) != tc.sends {
				t.Fatal("a failed or delayed email was claimed again")
			}
		})
	}
}

func TestRetrySchedulePostgres(t *testing.T) {
	db := openDB(t)
	for attempts, want := range map[int]time.Duration{0: 30 * time.Second, 1: 2 * time.Minute, 2: 8 * time.Minute, 3: 32 * time.Minute, 4: time.Hour, 5: time.Hour, 1000: time.Hour} {
		exec(t, db, `TRUNCATE public.outbox`)
		queue(t, db, firstID, payload, 0, attempts)
		row, found, err := Store{DB: db}.Claim(t.Context())
		if err != nil || !found || row.Attempts != attempts+1 {
			t.Fatalf("attempts=%d row=%+v found=%v err=%v", attempts, row, found, err)
		}
		if wait := states(t, db)[0].Wait; wait > want.Seconds() || wait < want.Seconds()-5 {
			t.Fatalf("attempts=%d wait=%vs, want %v", attempts, wait, want)
		}
	}
}

func TestClaimSkipsLockedRowsPostgres(t *testing.T) {
	db := openDB(t)
	queue(t, db, firstID, payload, time.Minute, 0)
	queue(t, db, secondID, payload, 0, 0)
	tx := db.Begin()
	defer tx.Rollback()
	first, found, err := Store{DB: tx}.Claim(t.Context())
	if err != nil || !found || first.EventID != firstID {
		t.Fatalf("row=%+v found=%v err=%v", first, found, err)
	}
	second, found, err := Store{DB: db}.Claim(t.Context())
	if err != nil || !found || second.EventID != secondID {
		t.Fatalf("row=%+v found=%v err=%v", second, found, err)
	}
	if _, found, err := (Store{DB: db}).Claim(t.Context()); err != nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestReplayPostgres(t *testing.T) {
	db := openDB(t)
	queue(t, db, firstID, payload, 48*time.Hour, 27)
	sender := &fakeSender{}
	worker, _ := newWorker(db, sender)
	worker.deliverNext(t.Context())
	if rows := states(t, db); len(rows) != 1 || rows[0].FailureReason != "expired" {
		t.Fatalf("rows=%+v", rows)
	}
	exec(t, db, `UPDATE public.outbox SET failed_at = NULL, failure_reason = NULL, attempts = 0,
		created_at = clock_timestamp(), next_attempt_at = clock_timestamp() WHERE event_id = ?`, firstID)
	if worker.deliverNext(t.Context()) != 0 || !slices.Equal(sender.keys, []string{firstID}) || len(states(t, db)) != 0 {
		t.Fatalf("keys=%v rows=%+v", sender.keys, states(t, db))
	}
}

func TestRunPostgres(t *testing.T) {
	db := openDB(t)
	queue(t, db, firstID, payload, time.Minute, 0)
	queue(t, db, secondID, payload, 0, 0)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	sender := &fakeSender{}
	sender.send = func(sendCtx context.Context) error {
		if len(sender.keys) == 1 {
			return errors.New("network")
		}
		cancel()
		<-sendCtx.Done()
		return sendCtx.Err()
	}
	worker, logs := newWorker(db, sender)
	worker.Run(ctx)
	if !slices.Equal(sender.keys, []string{firstID, secondID}) {
		t.Fatalf("keys=%v", sender.keys)
	}
	for _, row := range states(t, db) {
		if row.Failed || row.Attempts != 1 {
			t.Fatalf("row=%+v", row)
		}
	}
	if strings.Contains(logs.String(), "notify outbox failed") || strings.Contains(logs.String(), "notify email failed") {
		t.Fatalf("logs=%s", logs)
	}
}
