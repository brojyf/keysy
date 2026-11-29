package invitation

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/pgtest"
)

func TestStoreCancelPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const (
		owner        = "10000000-0000-0000-0000-000000000001"
		admin        = "10000000-0000-0000-0000-000000000002"
		developer    = "10000000-0000-0000-0000-000000000003"
		outsider     = "10000000-0000-0000-0000-000000000004"
		gone         = "10000000-0000-0000-0000-000000000005"
		acme         = "20000000-0000-0000-0000-000000000001"
		other        = "20000000-0000-0000-0000-000000000002"
		pendingDev   = "30000000-0000-0000-0000-000000000001"
		expiredAdmin = "30000000-0000-0000-0000-000000000002"
		pendingAdmin = "30000000-0000-0000-0000-000000000003"
		expiredDev   = "30000000-0000-0000-0000-000000000004"
		elsewhere    = "30000000-0000-0000-0000-000000000005"
		missing      = "30000000-0000-0000-0000-000000000009"
	)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx := db.WithContext(ctx).Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec(`INSERT INTO auth.users (id, email) VALUES
			('10000000-0000-0000-0000-000000000001', 'owner@example.com'),
			('10000000-0000-0000-0000-000000000002', 'admin@example.com'),
			('10000000-0000-0000-0000-000000000003', 'developer@example.com'),
			('10000000-0000-0000-0000-000000000004', 'outsider@example.com'),
			('10000000-0000-0000-0000-000000000005', 'gone@example.com');
		UPDATE public.profiles SET deleted_at = now() WHERE id = '10000000-0000-0000-0000-000000000005';
		INSERT INTO public.orgs (id, name) VALUES
			('20000000-0000-0000-0000-000000000001', 'Acme'),
			('20000000-0000-0000-0000-000000000002', 'Other');
		INSERT INTO public.members (org_id, user_id, role) VALUES
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', 'owner'),
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'admin'),
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000003', 'developer'),
			('20000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000004', 'owner'),
			('20000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000005', 'admin');
		INSERT INTO public.invitations (id, org_id, email, role, started_at, last_sent_at, invited_by_email) VALUES
			('30000000-0000-0000-0000-000000000001', '20000000-0000-0000-0000-000000000001', 'pending-dev@example.com', 'developer',
				now() - interval '1 day', now() - interval '1 day', 'owner@example.com'),
			('30000000-0000-0000-0000-000000000002', '20000000-0000-0000-0000-000000000001', 'expired-admin@example.com', 'admin',
				now() - interval '8 days', now() - interval '8 days', 'owner@example.com'),
			('30000000-0000-0000-0000-000000000003', '20000000-0000-0000-0000-000000000001', 'pending-admin@example.com', 'admin',
				now(), now(), 'owner@example.com'),
			('30000000-0000-0000-0000-000000000004', '20000000-0000-0000-0000-000000000001', 'expired-dev@example.com', 'developer',
				now() - interval '8 days', now() - interval '8 days', 'owner@example.com'),
			('30000000-0000-0000-0000-000000000005', '20000000-0000-0000-0000-000000000002', 'elsewhere@example.com', 'developer',
				now(), now(), 'outsider@example.com')`).Error; err != nil {
		t.Fatal(err)
	}
	exists := func(t *testing.T, id string) bool {
		t.Helper()
		var found bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM public.invitations WHERE id = ?)`, id).Scan(&found).Error; err != nil {
			t.Fatal(err)
		}
		return found
	}
	store := Store{DB: tx}

	// Cases run in order: the error cases use rows that the later success cases delete.
	for _, tc := range []struct {
		name, callerID, orgID, invitationID, status string
		wantErr                                     error
	}{
		{name: "developer", callerID: developer, orgID: acme, invitationID: pendingDev, status: "pending", wantErr: ErrForbidden},
		{name: "developer and a missing invitation", callerID: developer, orgID: acme, invitationID: missing, status: "pending", wantErr: ErrInvitationNotFound},
		{name: "admin and an admin invitation", callerID: admin, orgID: acme, invitationID: pendingAdmin, status: "pending", wantErr: ErrForbidden},
		{name: "admin, an admin invitation, and a changed status", callerID: admin, orgID: acme, invitationID: pendingAdmin, status: "expired", wantErr: ErrForbidden},
		{name: "missing invitation", callerID: owner, orgID: acme, invitationID: missing, status: "pending", wantErr: ErrInvitationNotFound},
		{name: "invitation of another org", callerID: owner, orgID: acme, invitationID: elsewhere, status: "pending", wantErr: ErrInvitationNotFound},
		{name: "not a member", callerID: outsider, orgID: acme, invitationID: pendingDev, status: "pending", wantErr: ErrOrgNotFound},
		{name: "caller scheduled for deletion", callerID: gone, orgID: other, invitationID: elsewhere, status: "pending", wantErr: ErrOrgNotFound},
		{name: "expired expected, pending found", callerID: admin, orgID: acme, invitationID: pendingDev, status: "expired", wantErr: ErrInvitationChanged},
		{name: "pending expected, expired found", callerID: owner, orgID: acme, invitationID: expiredAdmin, status: "pending", wantErr: ErrInvitationChanged},
		{name: "admin cancels a pending developer invitation", callerID: admin, orgID: acme, invitationID: pendingDev, status: "pending"},
		{name: "admin deletes an expired developer invitation", callerID: admin, orgID: acme, invitationID: expiredDev, status: "expired"},
		{name: "owner cancels a pending admin invitation", callerID: owner, orgID: acme, invitationID: pendingAdmin, status: "pending"},
		{name: "owner deletes an expired admin invitation", callerID: owner, orgID: acme, invitationID: expiredAdmin, status: "expired"},
		{name: "repeated request", callerID: owner, orgID: acme, invitationID: expiredAdmin, status: "expired", wantErr: ErrInvitationNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := exists(t, tc.invitationID)
			if err := store.Cancel(ctx, tc.callerID, tc.orgID, tc.invitationID, tc.status); !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %v, want %v", err, tc.wantErr)
			}
			if after := exists(t, tc.invitationID); after != (before && tc.wantErr != nil) {
				t.Fatalf("invitation exists = %v after the call", after)
			}
		})
	}
	var outbox int
	if err := tx.Raw(`SELECT count(*) FROM public.outbox`).Scan(&outbox).Error; err != nil || outbox != 0 {
		t.Fatalf("outbox rows = %d, %v; want 0", outbox, err)
	}
}

// An Admin cancels a Developer invitation while the Owner changes it to Admin and holds the row.
// The cancel waits, then sees the Admin role and returns ErrForbidden without deleting the row.
func TestStoreCancelDuringRoleChangePostgres(t *testing.T) {
	db := pgtest.Open(t)
	const (
		admin      = "10000000-0000-0000-0000-000000000002"
		acme       = "20000000-0000-0000-0000-000000000001"
		invitation = "30000000-0000-0000-0000-000000000001"
	)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.Exec(`INSERT INTO auth.users (id, email) VALUES ('10000000-0000-0000-0000-000000000002', 'admin@example.com');
		INSERT INTO public.orgs (id, name) VALUES ('20000000-0000-0000-0000-000000000001', 'Acme');
		INSERT INTO public.members (org_id, user_id, role) VALUES
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'admin');
		INSERT INTO public.invitations (id, org_id, email, role, started_at, last_sent_at, invited_by_email) VALUES
			('30000000-0000-0000-0000-000000000001', '20000000-0000-0000-0000-000000000001', 'sam@example.com', 'developer',
				now(), now(), 'admin@example.com')`).Error; err != nil {
		t.Fatal(err)
	}

	change := db.WithContext(ctx).Begin()
	defer change.Rollback()
	if err := change.Exec(`UPDATE public.invitations SET role = 'admin' WHERE id = ?`, invitation).Error; err != nil {
		t.Fatal(err)
	}
	var (
		cancelErr error
		done      = make(chan struct{})
	)
	go func() {
		defer close(done)
		cancelErr = Store{DB: db}.Cancel(ctx, admin, acme, invitation, "pending")
	}()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := db.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting).Error; err != nil {
			t.Fatal(err)
		}
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the cancel did not wait for the role change")
		}
	}
	if err := change.Commit().Error; err != nil {
		t.Fatal(err)
	}
	<-done

	var count int
	if err := db.Raw(`SELECT count(*) FROM public.invitations WHERE id = ?`, invitation).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if !errors.Is(cancelErr, ErrForbidden) || count != 1 {
		t.Fatalf("got %v, %d rows; want ErrForbidden, 1 row", cancelErr, count)
	}
}

// An Admin deletes an expired invitation while another Admin renews it and holds the row.
// The delete waits, then sees the pending invitation and returns ErrInvitationChanged without deleting it.
func TestStoreCancelDuringRenewalPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const (
		admin      = "10000000-0000-0000-0000-000000000002"
		acme       = "20000000-0000-0000-0000-000000000001"
		invitation = "30000000-0000-0000-0000-000000000001"
	)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.Exec(`INSERT INTO auth.users (id, email) VALUES ('10000000-0000-0000-0000-000000000002', 'admin@example.com');
		INSERT INTO public.orgs (id, name) VALUES ('20000000-0000-0000-0000-000000000001', 'Acme');
		INSERT INTO public.members (org_id, user_id, role) VALUES
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'admin');
		INSERT INTO public.invitations (id, org_id, email, role, started_at, last_sent_at, invited_by_email) VALUES
			('30000000-0000-0000-0000-000000000001', '20000000-0000-0000-0000-000000000001', 'sam@example.com', 'developer',
				now() - interval '8 days', now() - interval '8 days', 'admin@example.com')`).Error; err != nil {
		t.Fatal(err)
	}

	renewal := db.WithContext(ctx).Begin()
	defer renewal.Rollback()
	if err := renewal.Exec(`UPDATE public.invitations SET started_at = now(), last_sent_at = now() WHERE id = ?`, invitation).Error; err != nil {
		t.Fatal(err)
	}
	var (
		cancelErr error
		done      = make(chan struct{})
	)
	go func() {
		defer close(done)
		cancelErr = Store{DB: db}.Cancel(ctx, admin, acme, invitation, "expired")
	}()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := db.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting).Error; err != nil {
			t.Fatal(err)
		}
		if waiting == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the delete did not wait for the renewal")
		}
	}
	if err := renewal.Commit().Error; err != nil {
		t.Fatal(err)
	}
	<-done

	var count int
	if err := db.Raw(`SELECT count(*) FROM public.invitations WHERE id = ?`, invitation).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	if !errors.Is(cancelErr, ErrInvitationChanged) || count != 1 {
		t.Fatalf("got %v, %d rows; want ErrInvitationChanged, 1 row", cancelErr, count)
	}
}
