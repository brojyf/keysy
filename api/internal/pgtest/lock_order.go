package pgtest

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"
)

type LockOrder struct {
	Parent, Child, LaterParent, Finish string
	Run                                func(context.Context) error
}

func WaitsWithoutLocking(t *testing.T, db *gorm.DB, order LockOrder) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	blocker := db.WithContext(ctx).Begin()
	defer blocker.Rollback()
	var pid int
	if err := blocker.Raw("SELECT pg_backend_pid()").Scan(&pid).Error; err != nil {
		t.Fatal(err)
	}
	if err := blocker.Exec(order.Parent).Error; err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- order.Run(ctx) }()
	for waiting := 0; waiting == 0; {
		if err := db.WithContext(ctx).Raw("SELECT count(*) FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid))", pid).Scan(&waiting).Error; err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-result:
			t.Fatalf("returned before the parent row was free: %v", err)
		default:
		}
	}
	if err := blocker.Exec(order.Child).Error; err != nil {
		t.Fatalf("child row is locked: %v", err)
	}
	if err := blocker.Exec(order.LaterParent).Error; err != nil {
		t.Fatalf("later parent row is locked: %v", err)
	}
	if err := blocker.Exec(order.Finish).Error; err != nil {
		t.Fatal(err)
	}
	if err := blocker.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
