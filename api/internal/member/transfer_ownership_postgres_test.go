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
)

func TestStoreTransferOwnershipPostgres(t *testing.T) {
	db := pgtest.Open(t)
	if err := db.Exec(`INSERT INTO auth.users (id, email, raw_user_meta_data) VALUES
			('10000000-0000-0000-0000-000000000001', 'admin@example.com', '{"full_name": "Admin"}'),
			('10000000-0000-0000-0000-000000000003', 'deleting@example.com', '{"full_name": "Deleting"}'),
			('10000000-0000-0000-0000-000000000004', 'dev@example.com', '{"full_name": "Dev"}'),
			('10000000-0000-0000-0000-000000000006', 'other@example.com', '{"full_name": "Other"}'),
			('10000000-0000-0000-0000-000000000007', 'owner@example.com', '{"full_name": "Owner"}');
		UPDATE public.profiles SET deleted_at = now() WHERE id = '10000000-0000-0000-0000-000000000003';
		INSERT INTO public.orgs (id, name) VALUES
			('20000000-0000-0000-0000-000000000001', 'Org'),
			('20000000-0000-0000-0000-000000000002', 'Other');
		INSERT INTO public.members (org_id, user_id, role) VALUES
			('20000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000006', 'owner'),
			('20000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000004', 'developer'),
			('20000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000007', 'developer')`).Error; err != nil {
		t.Fatal(err)
	}
	reset := func(t *testing.T) {
		t.Helper()
		if err := db.Exec(`DELETE FROM public.outbox;
			DELETE FROM public.members WHERE org_id = '20000000-0000-0000-0000-000000000001';
			UPDATE public.profiles SET deleted_at = NULL WHERE id <> '10000000-0000-0000-0000-000000000003';
			INSERT INTO public.members (org_id, user_id, role) VALUES
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000007', 'owner'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', 'admin'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000004', 'developer'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000003', 'admin')`).Error; err != nil {
			t.Fatal(err)
		}
	}
	roles := func(t *testing.T, orgID string) map[string]string {
		t.Helper()
		var rows []struct{ UserID, Role string }
		if err := db.Raw("SELECT user_id, role FROM public.members WHERE org_id = ?", orgID).Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		got := make(map[string]string, len(rows))
		for _, row := range rows {
			got[row.UserID] = row.Role
		}
		return got
	}
	initial := map[string]string{ownerID: "owner", adminID: "admin", devID: "developer", deletingID: "admin"}
	otherInitial := map[string]string{otherID: "owner", devID: "developer", ownerID: "developer"}
	sameRoles := func(got, want map[string]string) bool {
		if len(got) != len(want) {
			return false
		}
		for userID, role := range want {
			if got[userID] != role {
				return false
			}
		}
		return true
	}
	with := func(changes map[string]string) map[string]string {
		want := make(map[string]string, len(initial))
		for userID, role := range initial {
			want[userID] = role
		}
		for userID, role := range changes {
			want[userID] = role
		}
		return want
	}
	store := Store{DB: db}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, tc := range []struct {
		name, caller, org, target string
		want                      error
		previousRole              string
		roles                     map[string]string
	}{
		{name: "owner transfers to developer", caller: ownerID, org: orgID, target: devID,
			previousRole: "developer", roles: with(map[string]string{ownerID: "admin", devID: "owner"})},
		{name: "owner transfers to admin", caller: ownerID, org: orgID, target: adminID,
			previousRole: "admin", roles: with(map[string]string{ownerID: "admin", adminID: "owner"})},
		{name: "owner cannot transfer to self", caller: ownerID, org: orgID, target: ownerID, want: ErrTransferForbidden},
		{name: "admin cannot transfer", caller: adminID, org: orgID, target: devID, want: ErrTransferForbidden},
		{name: "developer cannot transfer", caller: devID, org: orgID, target: adminID, want: ErrTransferForbidden},
		{name: "deleting target", caller: ownerID, org: orgID, target: deletingID, want: ErrMemberDeleting},
		{name: "missing target", caller: ownerID, org: orgID, target: otherID, want: ErrMemberNotFound},
		{name: "missing target before forbidden", caller: devID, org: orgID, target: otherID, want: ErrMemberNotFound},
		{name: "nonmember caller", caller: otherID, org: orgID, target: devID, want: ErrOrgNotFound},
		{name: "deleting caller", caller: deletingID, org: orgID, target: devID, want: ErrOrgNotFound},
		{name: "missing org", caller: ownerID, org: missingOrg, target: devID, want: ErrOrgNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reset(t)
			err := store.TransferOwnership(ctx, tc.caller, tc.org, tc.target)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			var wantPayload map[string]any
			if tc.want == nil {
				emails := map[string]string{ownerID: "owner@example.com", adminID: "admin@example.com", devID: "dev@example.com"}
				wantPayload = map[string]any{"org_id": tc.org, "action": "owner_transferred", "actor_email": emails[tc.caller], "details": map[string]any{"member_email": emails[tc.target], "previous_role": tc.previousRole}}
			}
			assertAuditOutbox(t, db, wantPayload)
			if tc.want == nil {
				if err := db.Exec("DELETE FROM public.outbox").Error; err != nil {
					t.Fatal(err)
				}
				if err := store.TransferOwnership(ctx, tc.caller, tc.org, tc.target); !errors.Is(err, ErrTransferForbidden) {
					t.Fatalf("repeat request: got %v, want %v", err, ErrTransferForbidden)
				}
				assertAuditOutbox(t, db, nil)
			}
			want := tc.roles
			if want == nil {
				want = initial
			}
			if got := roles(t, orgID); !sameRoles(got, want) {
				t.Fatalf("roles %v, want %v", got, want)
			}
			if got := roles(t, otherOrgID); !sameRoles(got, otherInitial) {
				t.Fatalf("other org roles %v", got)
			}
		})
	}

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
	t.Run("account deletion before transfer", func(t *testing.T) {
		reset(t)
		var deleteErr, transferErr error
		startInOrder(t,
			func() { deleteErr = profile.Store{DB: db}.ScheduleDeletion(ctx, devID) },
			func() { transferErr = store.TransferOwnership(ctx, ownerID, orgID, devID) },
		)
		if deleteErr != nil || !errors.Is(transferErr, ErrMemberDeleting) {
			t.Fatalf("delete=%v transfer=%v", deleteErr, transferErr)
		}
		if got := roles(t, orgID); !sameRoles(got, initial) {
			t.Fatalf("roles %v", got)
		}
	})
	t.Run("transfer before account deletion", func(t *testing.T) {
		reset(t)
		var deleteErr, transferErr error
		startInOrder(t,
			func() { transferErr = store.TransferOwnership(ctx, ownerID, orgID, devID) },
			func() { deleteErr = profile.Store{DB: db}.ScheduleDeletion(ctx, devID) },
		)
		var ownerErr *profile.OrgOwnerError
		if transferErr != nil || !errors.As(deleteErr, &ownerErr) {
			t.Fatalf("transfer=%v delete=%v", transferErr, deleteErr)
		}
		var deleting bool
		if err := db.Raw("SELECT deleted_at IS NOT NULL FROM public.profiles WHERE id = ?", devID).Scan(&deleting).Error; err != nil || deleting {
			t.Fatalf("deleting=%v err=%v", deleting, err)
		}
		if got := roles(t, orgID); !sameRoles(got, with(map[string]string{ownerID: "admin", devID: "owner"})) {
			t.Fatalf("roles %v", got)
		}
	})
	// The second transfer waits for the owner's row and then sees that the caller is an Admin.
	t.Run("two transfers at the same time", func(t *testing.T) {
		reset(t)
		blocker := db.Begin()
		if err := blocker.Exec("SELECT 1 FROM public.members WHERE org_id = ? AND user_id = ? FOR UPDATE", orgID, ownerID).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		var toDevErr, toAdminErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); toDevErr = store.TransferOwnership(ctx, ownerID, orgID, devID) }()
		waitForLockWaiters(t, db, blocker, 1)
		go func() { defer wg.Done(); toAdminErr = store.TransferOwnership(ctx, ownerID, orgID, adminID) }()
		waitForLockWaiters(t, db, blocker, 2)
		if err := blocker.Commit().Error; err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if toDevErr != nil || !errors.Is(toAdminErr, ErrTransferForbidden) {
			t.Fatalf("to developer=%v to admin=%v", toDevErr, toAdminErr)
		}
		if got := roles(t, orgID); !sameRoles(got, with(map[string]string{ownerID: "admin", devID: "owner"})) {
			t.Fatalf("roles %v", got)
		}
	})
	// The org deletion queues for the owner's row first, then the transfer queues behind the org deletion on the org row.
	t.Run("org deletion and transfer at the same time", func(t *testing.T) {
		reset(t)
		blocker := db.Begin()
		if err := blocker.Exec("SELECT 1 FROM public.members WHERE org_id = ? AND user_id = ? FOR UPDATE", orgID, ownerID).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		var deleted bool
		var deleteErr, transferErr error
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); deleted, deleteErr = org.Store{DB: db}.Delete(ctx, ownerID, orgID) }()
		waitForLockWaiters(t, db, blocker, 1)
		go func() { defer wg.Done(); transferErr = store.TransferOwnership(ctx, ownerID, orgID, devID) }()
		waitForLockWaiters(t, db, blocker, 2)
		if err := blocker.Commit().Error; err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if !deleted || deleteErr != nil || !errors.Is(transferErr, ErrOrgNotFound) {
			t.Fatalf("delete: deleted=%v err=%v; transfer: %v", deleted, deleteErr, transferErr)
		}
		if err := db.Exec("INSERT INTO public.orgs (id, name) VALUES (?, 'Org')", orgID).Error; err != nil {
			t.Fatal(err)
		}
	})
	// The org deletion starts while the caller is the Owner and waits for the org row.
	// The transfer shares the blocker's row lock, so it commits before the deletion continues.
	t.Run("transfer before org deletion", func(t *testing.T) {
		reset(t)
		blocker := db.Begin()
		if err := blocker.Exec("SELECT 1 FROM public.orgs WHERE id = ? FOR KEY SHARE", orgID).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		var deleted bool
		var deleteErr error
		deleteDone := make(chan struct{})
		go func() { defer close(deleteDone); deleted, deleteErr = org.Store{DB: db}.Delete(ctx, ownerID, orgID) }()
		waitForLockWaiters(t, db, blocker, 1)
		if err := store.TransferOwnership(ctx, ownerID, orgID, devID); err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		if err := blocker.Commit().Error; err != nil {
			t.Fatal(err)
		}
		<-deleteDone
		if deleted || deleteErr != nil {
			t.Fatalf("deleted=%v err=%v", deleted, deleteErr)
		}
		if got := roles(t, orgID); !sameRoles(got, with(map[string]string{ownerID: "admin", devID: "owner"})) {
			t.Fatalf("roles %v", got)
		}
	})
}
