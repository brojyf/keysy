package member

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/org"
	"github.com/brojyf/keysy/api/internal/pgtest"
	"github.com/brojyf/keysy/api/internal/profile"
	"gorm.io/gorm"
)

func TestStoreChangeRolePostgres(t *testing.T) {
	db := pgtest.Open(t)
	if err := db.Exec(`INSERT INTO auth.users (id, email, raw_user_meta_data) VALUES
			('10000000-0000-0000-0000-000000000001', 'admin@example.com', '{"full_name": "Admin"}'),
			('10000000-0000-0000-0000-000000000002', 'admin2@example.com', '{"full_name": "Admin Two"}'),
			('10000000-0000-0000-0000-000000000003', 'deleting@example.com', '{"full_name": "Deleting"}'),
			('10000000-0000-0000-0000-000000000004', 'dev@example.com', '{"full_name": "Dev"}'),
			('10000000-0000-0000-0000-000000000005', 'dev2@example.com', '{"full_name": "Dev Two"}'),
			('10000000-0000-0000-0000-000000000006', 'other@example.com', '{"full_name": "Other"}'),
			('10000000-0000-0000-0000-000000000007', 'owner@example.com', '{"full_name": "Owner"}');
		UPDATE public.profiles SET deleted_at = now() WHERE id = '10000000-0000-0000-0000-000000000003';
		INSERT INTO public.orgs (id, name) VALUES
			('20000000-0000-0000-0000-000000000001', 'Org'),
			('20000000-0000-0000-0000-000000000002', 'Other');
		INSERT INTO public.members (org_id, user_id, role) VALUES
			('20000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000006', 'owner'),
			('20000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000004', 'developer')`).Error; err != nil {
		t.Fatal(err)
	}
	reset := func(t *testing.T) {
		t.Helper()
		if err := db.Exec(`DELETE FROM public.audit_events;
			DELETE FROM public.members WHERE org_id = '20000000-0000-0000-0000-000000000001';
			UPDATE public.profiles SET deleted_at = NULL WHERE id <> '10000000-0000-0000-0000-000000000003';
			INSERT INTO public.members (org_id, user_id, role) VALUES
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000007', 'owner'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', 'admin'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'admin'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000004', 'developer'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000005', 'developer'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000003', 'admin')`).Error; err != nil {
			t.Fatal(err)
		}
	}
	roleOf := func(t *testing.T, orgID, userID string) string {
		t.Helper()
		var role string
		if err := db.Raw("SELECT role FROM public.members WHERE org_id = ? AND user_id = ?", orgID, userID).Scan(&role).Error; err != nil {
			t.Fatal(err)
		}
		return role
	}
	store := Store{DB: db}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, tc := range []struct {
		name, caller, org, target, role string
		want                            error
		changed                         Member
	}{
		{name: "owner promotes developer", caller: ownerID, org: orgID, target: devID, role: "admin",
			changed: Member{UserID: devID, Name: "Dev", Email: "dev@example.com", Role: "admin"}},
		{name: "owner demotes admin", caller: ownerID, org: orgID, target: adminID, role: "developer",
			changed: Member{UserID: adminID, Name: "Admin", Email: "admin@example.com", Role: "developer"}},
		{name: "same role", caller: ownerID, org: orgID, target: devID, role: "developer",
			changed: Member{UserID: devID, Name: "Dev", Email: "dev@example.com", Role: "developer"}},
		{name: "owner cannot change self", caller: ownerID, org: orgID, target: ownerID, role: "admin", want: ErrRoleForbidden},
		{name: "admin cannot promote developer", caller: adminID, org: orgID, target: devID, role: "admin", want: ErrRoleForbidden},
		{name: "admin cannot demote admin", caller: adminID, org: orgID, target: admin2ID, role: "developer", want: ErrRoleForbidden},
		{name: "admin cannot change self", caller: adminID, org: orgID, target: adminID, role: "developer", want: ErrRoleForbidden},
		{name: "developer cannot promote developer", caller: devID, org: orgID, target: dev2ID, role: "admin", want: ErrRoleForbidden},
		{name: "deleting target", caller: ownerID, org: orgID, target: deletingID, role: "developer", want: ErrMemberDeleting},
		{name: "missing target", caller: ownerID, org: orgID, target: otherID, role: "admin", want: ErrMemberNotFound},
		{name: "missing target before forbidden", caller: devID, org: orgID, target: otherID, role: "admin", want: ErrMemberNotFound},
		{name: "nonmember caller", caller: otherID, org: orgID, target: devID, role: "admin", want: ErrOrgNotFound},
		{name: "deleting caller", caller: deletingID, org: orgID, target: devID, role: "admin", want: ErrOrgNotFound},
		{name: "missing org", caller: ownerID, org: missingOrg, target: devID, role: "admin", want: ErrOrgNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			before := roleOf(t, orgID, tc.target)
			got, err := store.ChangeRole(ctx, tc.caller, tc.org, tc.target, tc.role)
			if !errors.Is(err, tc.want) || got != tc.changed {
				t.Fatalf("got %+v, %v; want %+v, %v", got, err, tc.changed, tc.want)
			}
			wantRole := before
			if tc.want == nil {
				wantRole = tc.role
			}
			if role := roleOf(t, orgID, tc.target); role != wantRole {
				t.Fatalf("stored role %q, want %q", role, wantRole)
			}
			var wantEvent map[string]any
			if tc.want == nil && before != tc.role {
				wantEvent = map[string]any{"org_id": tc.org, "action": "member_role_changed", "actor_email": "owner@example.com", "target": tc.changed.Email, "details": map[string]any{"role": tc.role}}
			}
			assertAuditEvent(t, db, wantEvent)
			if role := roleOf(t, otherOrgID, devID); role != "developer" {
				t.Fatalf("other org role %q", role)
			}
		})
	}

	// The audit insert runs after the role update, so a failed insert must roll the update back.
	t.Run("audit insert failure keeps the role", func(t *testing.T) {
		reset(t)
		blocker := db.Begin()
		if err := blocker.Exec("LOCK TABLE public.audit_events IN EXCLUSIVE MODE").Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		changeCtx, cancelChange := context.WithCancel(ctx)
		var changeErr error
		done := make(chan struct{})
		go func() { defer close(done); _, changeErr = store.ChangeRole(changeCtx, ownerID, orgID, devID, "admin") }()
		waitForLockWaiters(t, db, blocker, 1)
		cancelChange()
		<-done
		if err := blocker.Rollback().Error; err != nil {
			t.Fatal(err)
		}
		if changeErr == nil {
			t.Fatal("change succeeded, want the audit insert error")
		}
		if role := roleOf(t, orgID, devID); role != "developer" {
			t.Fatalf("role %q", role)
		}
		assertAuditEvent(t, db, nil)
	})

	// The audit time comes from audit_events.occurred_at. It must be taken under the member lock, not at transaction start,
	// or a request that waits for the lock gets an earlier time than the change that committed before it.
	t.Run("audit time is taken after the member lock", func(t *testing.T) {
		reset(t)
		blocker := db.Begin()
		if err := blocker.Exec("SELECT 1 FROM public.members WHERE org_id = ? AND user_id = ? FOR UPDATE", orgID, devID).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		var changeErr error
		done := make(chan struct{})
		go func() { defer close(done); _, changeErr = store.ChangeRole(ctx, ownerID, orgID, devID, "admin") }()
		waitForLockWaiters(t, db, blocker, 1)
		var released time.Time
		if err := blocker.Raw("SELECT clock_timestamp()").Scan(&released).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		if err := blocker.Commit().Error; err != nil {
			t.Fatal(err)
		}
		<-done
		if changeErr != nil {
			t.Fatal(changeErr)
		}
		var occurredAt time.Time
		if err := db.Raw("SELECT occurred_at FROM public.audit_events").Scan(&occurredAt).Error; err != nil {
			t.Fatal(err)
		}
		if occurredAt.Before(released) {
			t.Fatalf("audit time %v is before the lock release at %v", occurredAt, released)
		}
	})

	// startInOrder holds the target's profile row, which every request locks first,
	// and starts each request only after the previous one waits for a lock, so they get the lock in this order.
	startInOrder := func(t *testing.T, requests ...func()) {
		t.Helper()
		blocker := db.Begin()
		if err := blocker.Exec("SELECT 1 FROM public.profiles WHERE id = ? FOR UPDATE", devID).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for i, request := range requests {
			wg.Add(1)
			go func() { defer wg.Done(); request() }()
			waitForLockWaiters(t, db, blocker, i+1)
		}
		if err := blocker.Commit().Error; err != nil {
			t.Fatal(err)
		}
		wg.Wait()
	}
	t.Run("account deletion before role change", func(t *testing.T) {
		reset(t)
		var deleteErr, changeErr error
		startInOrder(t,
			func() { deleteErr = profile.Store{DB: db}.ScheduleDeletion(ctx, devID) },
			func() { _, changeErr = store.ChangeRole(ctx, ownerID, orgID, devID, "admin") },
		)
		if deleteErr != nil || !errors.Is(changeErr, ErrMemberDeleting) {
			t.Fatalf("delete=%v change=%v", deleteErr, changeErr)
		}
		if role := roleOf(t, orgID, devID); role != "developer" {
			t.Fatalf("role %q", role)
		}
	})
	t.Run("role change before account deletion", func(t *testing.T) {
		reset(t)
		var deleteErr, changeErr error
		startInOrder(t,
			func() { _, changeErr = store.ChangeRole(ctx, ownerID, orgID, devID, "admin") },
			func() { deleteErr = profile.Store{DB: db}.ScheduleDeletion(ctx, devID) },
		)
		if changeErr != nil || deleteErr != nil {
			t.Fatalf("change=%v delete=%v", changeErr, deleteErr)
		}
		var deleting bool
		if err := db.Raw("SELECT deleted_at IS NOT NULL FROM public.profiles WHERE id = ?", devID).Scan(&deleting).Error; err != nil || !deleting {
			t.Fatalf("deleting=%v err=%v", deleting, err)
		}
		if role := roleOf(t, orgID, devID); role != "admin" {
			t.Fatalf("role %q", role)
		}
	})
	// Remove reads the caller's role under FOR UPDATE, so it sees a demotion committed while it waits.
	t.Run("admin demotion before member removal", func(t *testing.T) {
		reset(t)
		blocker := db.Begin()
		if err := blocker.Exec("SELECT 1 FROM public.members WHERE org_id = ? AND user_id = ? FOR UPDATE", orgID, adminID).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		var changeErr, removeErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _, changeErr = store.ChangeRole(ctx, ownerID, orgID, adminID, "developer") }()
		waitForLockWaiters(t, db, blocker, 1)
		go func() { defer wg.Done(); removeErr = store.Remove(ctx, adminID, orgID, devID) }()
		waitForLockWaiters(t, db, blocker, 2)
		if err := blocker.Commit().Error; err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if changeErr != nil || !errors.Is(removeErr, ErrRemoveForbidden) {
			t.Fatalf("change=%v remove=%v", changeErr, removeErr)
		}
		if role := roleOf(t, orgID, adminID); role != "developer" {
			t.Fatalf("admin role %q", role)
		}
		if role := roleOf(t, orgID, devID); role != "developer" {
			t.Fatalf("target role %q", role)
		}
	})
	// Org deletion cascades to member rows in its own order, so role changes lock the org row before member rows.
	// The org deletion queues for the owner's row first, then the role change queues behind the org deletion.
	t.Run("org deletion and role change at the same time", func(t *testing.T) {
		reset(t)
		blocker := db.Begin()
		if err := blocker.Exec("SELECT 1 FROM public.members WHERE org_id = ? AND user_id = ? FOR UPDATE", orgID, ownerID).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		var deleted bool
		var deleteErr, changeErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); deleted, deleteErr = org.Store{DB: db}.Delete(ctx, ownerID, orgID) }()
		waitForLockWaiters(t, db, blocker, 1)
		go func() { defer wg.Done(); _, changeErr = store.ChangeRole(ctx, ownerID, orgID, devID, "admin") }()
		waitForLockWaiters(t, db, blocker, 2)
		if err := blocker.Commit().Error; err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if !deleted || deleteErr != nil || !errors.Is(changeErr, ErrOrgNotFound) {
			t.Fatalf("delete: deleted=%v err=%v; change: %v", deleted, deleteErr, changeErr)
		}
		if err := db.Exec("INSERT INTO public.orgs (id, name) VALUES (?, 'Org')", orgID).Error; err != nil {
			t.Fatal(err)
		}
	})
}

// waitForLockWaiters waits until want sessions wait for a lock, and rolls back blocker on failure.
func waitForLockWaiters(t *testing.T, db, blocker *gorm.DB, want int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := db.Raw("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		if waiting >= want {
			return
		}
		if time.Now().After(deadline) {
			blocker.Rollback()
			t.Fatalf("only %d of %d requests waited for a lock", waiting, want)
		}
	}
}
