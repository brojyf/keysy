package invitation

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/pgtest"
)

func TestStoreChangeRolePostgres(t *testing.T) {
	db := pgtest.Open(t)
	const (
		owner     = "10000000-0000-0000-0000-000000000001"
		admin     = "10000000-0000-0000-0000-000000000002"
		developer = "10000000-0000-0000-0000-000000000003"
		outsider  = "10000000-0000-0000-0000-000000000004"
		gone      = "10000000-0000-0000-0000-000000000005"
		acme      = "20000000-0000-0000-0000-000000000001"
		other     = "20000000-0000-0000-0000-000000000002"
		pending   = "30000000-0000-0000-0000-000000000001"
		expired   = "30000000-0000-0000-0000-000000000002"
		elsewhere = "30000000-0000-0000-0000-000000000003"
		missing   = "30000000-0000-0000-0000-000000000009"
	)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Keep now() fixed so expiresAt and status can be checked exactly, and roll back all fixtures.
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
			('30000000-0000-0000-0000-000000000001', '20000000-0000-0000-0000-000000000001', 'pending@example.com', 'developer',
				now() - interval '1 day', now() - interval '2 hours', 'owner@example.com'),
			('30000000-0000-0000-0000-000000000002', '20000000-0000-0000-0000-000000000001', 'expired@example.com', 'admin',
				now() - interval '8 days', now() - interval '8 days', 'owner@example.com'),
			('30000000-0000-0000-0000-000000000003', '20000000-0000-0000-0000-000000000002', 'elsewhere@example.com', 'developer',
				now(), now(), 'outsider@example.com')`).Error; err != nil {
		t.Fatal(err)
	}
	type stored struct {
		Role                  string
		StartedAt, LastSentAt time.Time
		RowVersion            string // ctid changes whenever the row is rewritten
	}
	read := func(t *testing.T, id string) stored {
		t.Helper()
		var row stored
		if err := tx.Raw(`SELECT role, started_at, last_sent_at, ctid::text AS row_version FROM public.invitations WHERE id = ?`, id).Scan(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	var now time.Time
	if err := tx.Raw(`SELECT now()`).Scan(&now).Error; err != nil {
		t.Fatal(err)
	}
	store := Store{DB: tx}

	for _, tc := range []struct {
		name, callerID, orgID, invitationID, role string
		want                                      Invitation
		wantErr                                   error
	}{
		{name: "owner changes a pending invitation", callerID: owner, orgID: acme, invitationID: pending, role: "admin",
			want: Invitation{ID: pending, Email: "pending@example.com", Role: "admin", Status: "pending", ExpiresAt: now.Add(6 * 24 * time.Hour).UTC()}},
		{name: "owner changes an expired invitation", callerID: owner, orgID: acme, invitationID: expired, role: "developer",
			want: Invitation{ID: expired, Email: "expired@example.com", Role: "developer", Status: "expired", ExpiresAt: now.Add(-24 * time.Hour).UTC()}},
		{name: "same role is a no-op", callerID: owner, orgID: acme, invitationID: expired, role: "developer",
			want: Invitation{ID: expired, Email: "expired@example.com", Role: "developer", Status: "expired", ExpiresAt: now.Add(-24 * time.Hour).UTC()}},
		{name: "admin", callerID: admin, orgID: acme, invitationID: pending, role: "developer", wantErr: ErrForbidden},
		{name: "developer", callerID: developer, orgID: acme, invitationID: pending, role: "developer", wantErr: ErrForbidden},
		{name: "developer and a missing invitation", callerID: developer, orgID: acme, invitationID: missing, role: "admin", wantErr: ErrInvitationNotFound},
		{name: "missing invitation", callerID: owner, orgID: acme, invitationID: missing, role: "admin", wantErr: ErrInvitationNotFound},
		{name: "invitation of another org", callerID: owner, orgID: acme, invitationID: elsewhere, role: "admin", wantErr: ErrInvitationNotFound},
		{name: "not a member", callerID: outsider, orgID: acme, invitationID: pending, role: "admin", wantErr: ErrOrgNotFound},
		{name: "caller scheduled for deletion", callerID: gone, orgID: other, invitationID: elsewhere, role: "admin", wantErr: ErrOrgNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := read(t, tc.invitationID)
			got, err := store.ChangeRole(ctx, tc.callerID, tc.orgID, tc.invitationID, tc.role)
			if !errors.Is(err, tc.wantErr) || got != tc.want {
				t.Fatalf("got %+v, %v; want %+v, %v", got, err, tc.want, tc.wantErr)
			}
			after := read(t, tc.invitationID)
			if rewritten, want := after.RowVersion != before.RowVersion, tc.wantErr == nil && before.Role != tc.role; rewritten != want {
				t.Fatalf("row rewritten = %v, want %v", rewritten, want)
			}
			if tc.wantErr == nil {
				before.Role = tc.role
			}
			if !after.StartedAt.Equal(before.StartedAt) || !after.LastSentAt.Equal(before.LastSentAt) || after.Role != before.Role {
				t.Fatalf("row = %+v, want %+v", after, before)
			}
		})
	}
	var outbox int
	if err := tx.Raw(`SELECT count(*) FROM public.outbox`).Scan(&outbox).Error; err != nil || outbox != 0 {
		t.Fatalf("outbox rows = %d, %v; want 0", outbox, err)
	}
}

// The Owner sets admin on an expired admin invitation while a renewal to developer holds the row.
// The change waits for the renewal, so every response field comes from one version of the row.
func TestStoreChangeRoleDuringRenewalPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const (
		owner      = "10000000-0000-0000-0000-000000000001"
		acme       = "20000000-0000-0000-0000-000000000001"
		invitation = "30000000-0000-0000-0000-000000000001"
	)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := db.Exec(`INSERT INTO auth.users (id, email) VALUES ('10000000-0000-0000-0000-000000000001', 'owner@example.com');
		INSERT INTO public.orgs (id, name) VALUES ('20000000-0000-0000-0000-000000000001', 'Acme');
		INSERT INTO public.members (org_id, user_id, role) VALUES
			('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', 'owner');
		INSERT INTO public.invitations (id, org_id, email, role, started_at, last_sent_at, invited_by_email) VALUES
			('30000000-0000-0000-0000-000000000001', '20000000-0000-0000-0000-000000000001', 'expired@example.com', 'admin',
				now() - interval '8 days', now() - interval '8 days', 'owner@example.com')`).Error; err != nil {
		t.Fatal(err)
	}

	renewal := db.WithContext(ctx).Begin()
	defer renewal.Rollback()
	if err := renewal.Exec(`UPDATE public.invitations SET role = 'developer', started_at = now(), last_sent_at = now()
		WHERE id = ?`, invitation).Error; err != nil {
		t.Fatal(err)
	}
	var (
		got       Invitation
		changeErr error
		done      = make(chan struct{})
	)
	go func() {
		defer close(done)
		got, changeErr = Store{DB: db}.ChangeRole(ctx, owner, acme, invitation, "admin")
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
			t.Fatal("the role change did not wait for the renewal")
		}
	}
	if err := renewal.Commit().Error; err != nil {
		t.Fatal(err)
	}
	<-done

	var stored struct {
		Role      string
		StartedAt time.Time
	}
	if err := db.Raw(`SELECT role, started_at FROM public.invitations WHERE id = ?`, invitation).Scan(&stored).Error; err != nil {
		t.Fatal(err)
	}
	want := Invitation{ID: invitation, Email: "expired@example.com", Role: "admin", Status: "pending",
		ExpiresAt: stored.StartedAt.Add(7 * 24 * time.Hour).UTC()}
	if changeErr != nil || got != want || stored.Role != "admin" {
		t.Fatalf("got %+v, %v; stored role %s; want %+v", got, changeErr, stored.Role, want)
	}
}
