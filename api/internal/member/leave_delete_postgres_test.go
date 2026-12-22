package member

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/pgtest"
)

func TestLeaveWaitsForOrgDeletionPostgres(t *testing.T) {
	db := pgtest.Open(t)
	for _, query := range []string{
		"INSERT INTO auth.users (id, email) VALUES ('10000000-0000-0000-0000-000000000004', 'leave@example.com')",
		"INSERT INTO public.orgs (id, name) VALUES ('20000000-0000-0000-0000-000000000001', 'Org')",
		"INSERT INTO public.members (org_id, user_id, role) VALUES ('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000004', 'developer')",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	blocker := db.WithContext(ctx).Begin()
	defer blocker.Rollback()
	var pid int
	if err := blocker.Raw("SELECT pg_backend_pid()").Scan(&pid).Error; err != nil {
		t.Fatal(err)
	}
	if err := blocker.Exec("SELECT 1 FROM public.orgs WHERE id = ? FOR UPDATE", orgID).Error; err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- (Store{DB: db}).Leave(ctx, devID, orgID) }()
	for {
		var waiting int
		if err := db.WithContext(ctx).Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE ? = ANY(pg_blocking_pids(pid)) AND query LIKE '%public.orgs%'`, pid).Scan(&waiting).Error; err != nil {
			t.Fatal(err)
		}
		if waiting == 1 {
			break
		}
		select {
		case err := <-result:
			t.Fatalf("leave returned before org deletion: %v", err)
		case <-ctx.Done():
			t.Fatal("leave did not wait for the org row")
		default:
		}
	}
	// NOWAIT proves Leave has not locked the member before waiting for the org.
	if err := blocker.Exec("SELECT 1 FROM public.members WHERE org_id = ? AND user_id = ? FOR UPDATE NOWAIT", orgID, devID).Error; err != nil {
		t.Fatalf("member row is locked: %v", err)
	}
	if err := blocker.Exec("DELETE FROM public.orgs WHERE id = ?", orgID).Error; err != nil {
		t.Fatal(err)
	}
	if err := blocker.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, ErrOrgNotFound) {
		t.Fatalf("leave returned %v, want ErrOrgNotFound", err)
	}
}
