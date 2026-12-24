package outbox

import (
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestDatabaseUnavailable(t *testing.T) {
	db, err := gorm.Open(postgres.Open("postgres://keysy_notify:secret@127.0.0.1:1/postgres"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	worker, logs := newWorker(db, sender)
	if wait := worker.deliverNext(t.Context()); wait != claimErrorDelay || len(sender.keys) != 0 {
		t.Fatalf("wait=%v sends=%d", wait, len(sender.keys))
	}
	if !strings.Contains(logs.String(), "notify outbox failed") || strings.Contains(logs.String(), "secret") {
		t.Fatalf("logs=%s", logs)
	}
}
