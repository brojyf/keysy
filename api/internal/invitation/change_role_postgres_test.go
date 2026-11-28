package invitation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/pgtest"
	"gorm.io/gorm"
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
	t.Run("same role changed again before the read", func(t *testing.T) {
		// Another request commits developer after the no-op update and before the read.
		const hook = "test:concurrent_role_change"
		fired := false
		if err := tx.Callback().Row().Before("gorm:row").Register(hook, func(db *gorm.DB) {
			if sql := db.Statement.SQL.String(); strings.HasPrefix(strings.TrimSpace(sql), "SELECT id, email,") {
				fired = true
				if _, err := db.Statement.ConnPool.ExecContext(ctx,
					`UPDATE public.invitations SET role = 'developer' WHERE id = $1`, pending); err != nil {
					t.Error(err)
				}
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer tx.Callback().Row().Remove(hook)
		got, err := store.ChangeRole(ctx, owner, acme, pending, "admin")
		if !fired {
			t.Fatal("the read after the no-op update did not run")
		}
		if err != nil || got.Role != "admin" {
			t.Fatalf("got %+v, %v; want role admin", got, err)
		}
	})
	var outbox int
	if err := tx.Raw(`SELECT count(*) FROM public.outbox`).Scan(&outbox).Error; err != nil || outbox != 0 {
		t.Fatalf("outbox rows = %d, %v; want 0", outbox, err)
	}
}
