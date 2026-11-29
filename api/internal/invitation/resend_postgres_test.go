package invitation

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/pgtest"
)

func TestStoreResendPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const (
		owner      = "10000000-0000-0000-0000-000000000001"
		admin      = "10000000-0000-0000-0000-000000000002"
		developer  = "10000000-0000-0000-0000-000000000003"
		outsider   = "10000000-0000-0000-0000-000000000004"
		gone       = "10000000-0000-0000-0000-000000000005"
		acme       = "20000000-0000-0000-0000-000000000001"
		other      = "20000000-0000-0000-0000-000000000002"
		devInvite  = "30000000-0000-0000-0000-000000000001"
		adminInv   = "30000000-0000-0000-0000-000000000002"
		expired    = "30000000-0000-0000-0000-000000000003"
		expiredAdm = "30000000-0000-0000-0000-000000000004"
		recent     = "30000000-0000-0000-0000-000000000005"
		elsewhere  = "30000000-0000-0000-0000-000000000006"
		missing    = "30000000-0000-0000-0000-000000000009"
	)
	if err := db.Exec(`INSERT INTO auth.users (id, email, raw_user_meta_data) VALUES
			('10000000-0000-0000-0000-000000000001', 'owner@example.com', '{"full_name": "Alex Chen"}'),
			('10000000-0000-0000-0000-000000000002', 'admin@example.com', '{"full_name": "Jordan Lee"}'),
			('10000000-0000-0000-0000-000000000003', 'developer@example.com', NULL),
			('10000000-0000-0000-0000-000000000004', 'outsider@example.com', NULL),
			('10000000-0000-0000-0000-000000000005', 'gone@example.com', NULL);
		UPDATE public.profiles SET deleted_at = now() WHERE id = '10000000-0000-0000-0000-000000000005'`).Error; err != nil {
		t.Fatal(err)
	}
	reset := func(t *testing.T, setup string) {
		t.Helper()
		if err := db.Exec(`DELETE FROM public.outbox; DELETE FROM public.invitations; DELETE FROM public.members; DELETE FROM public.orgs;
			INSERT INTO public.orgs (id, name) VALUES
				('20000000-0000-0000-0000-000000000001', 'Acme'),
				('20000000-0000-0000-0000-000000000002', 'Other');
			INSERT INTO public.members (org_id, user_id, role) VALUES
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000001', 'owner'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'admin'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000003', 'developer'),
				('20000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000005', 'admin'),
				('20000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000004', 'owner');
			INSERT INTO public.invitations (id, org_id, email, role, started_at, last_sent_at, invited_by_email) VALUES
				('30000000-0000-0000-0000-000000000001', '20000000-0000-0000-0000-000000000001', 'dev@example.com', 'developer',
					now() - interval '3 days', now() - interval '25 hours', 'someone@example.com'),
				('30000000-0000-0000-0000-000000000002', '20000000-0000-0000-0000-000000000001', 'boss@example.com', 'admin',
					now() - interval '3 days', now() - interval '3 days', 'owner@example.com'),
				('30000000-0000-0000-0000-000000000003', '20000000-0000-0000-0000-000000000001', 'late@example.com', 'developer',
					now() - interval '8 days', now() - interval '8 days', 'owner@example.com'),
				('30000000-0000-0000-0000-000000000004', '20000000-0000-0000-0000-000000000001', 'lateboss@example.com', 'admin',
					now() - interval '8 days', now() - interval '8 days', 'owner@example.com'),
				('30000000-0000-0000-0000-000000000005', '20000000-0000-0000-0000-000000000001', 'recent@example.com', 'developer',
					now() - interval '2 days', now() - interval '23 hours', 'owner@example.com'),
				('30000000-0000-0000-0000-000000000006', '20000000-0000-0000-0000-000000000002', 'elsewhere@example.com', 'developer',
					now() - interval '3 days', now() - interval '3 days', 'outsider@example.com')`).Error; err != nil {
			t.Fatal(err)
		}
		if setup != "" {
			if err := db.Exec(setup).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	type stored struct {
		Role, InvitedByEmail  string
		StartedAt, LastSentAt time.Time
	}
	read := func(t *testing.T, id string) stored {
		t.Helper()
		var row stored
		if err := db.Raw(`SELECT role, invited_by_email, started_at, last_sent_at FROM public.invitations WHERE id = ?`, id).Scan(&row).Error; err != nil {
			t.Fatal(err)
		}
		return row
	}
	count := func(t *testing.T, query string, args ...any) int {
		t.Helper()
		var n int
		if err := db.Raw(query, args...).Scan(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	sends := func(t *testing.T) int {
		return count(t, `SELECT invitation_window_sends FROM public.orgs WHERE id = ?`, acme)
	}
	store := Store{DB: db, WebAppURL: webApp}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, tc := range []struct {
		name, callerID, inviterName, invitationID, email string
	}{
		{name: "owner resends a developer invitation", callerID: owner, inviterName: "Alex Chen", invitationID: devInvite, email: "dev@example.com"},
		{name: "owner resends an admin invitation", callerID: owner, inviterName: "Alex Chen", invitationID: adminInv, email: "boss@example.com"},
		{name: "admin resends a developer invitation", callerID: admin, inviterName: "Jordan Lee", invitationID: devInvite, email: "dev@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reset(t, "")
			before := read(t, tc.invitationID)
			if err := store.Resend(ctx, tc.callerID, acme, tc.invitationID); err != nil {
				t.Fatal(err)
			}
			after := read(t, tc.invitationID)
			// Only last_sent_at moves; the 7-day period, role, and inviter stay.
			if !after.StartedAt.Equal(before.StartedAt) || after.Role != before.Role || after.InvitedByEmail != before.InvitedByEmail ||
				time.Since(after.LastSentAt) > time.Minute {
				t.Fatalf("before=%+v after=%+v", before, after)
			}
			var outbox []struct{ Type, Payload string }
			if err := db.Raw(`SELECT type, payload::text AS payload FROM public.outbox`).Scan(&outbox).Error; err != nil || len(outbox) != 1 || outbox[0].Type != "email" {
				t.Fatalf("outbox=%v err=%v", outbox, err)
			}
			var payload invitationEmail
			if err := json.Unmarshal([]byte(outbox[0].Payload), &payload); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{
				"ORG_NAME":       "Acme",
				"INVITER_NAME":   tc.inviterName,
				"INVITATION_URL": "https://app.keysy.test/invitations/" + tc.invitationID,
				"EXPIRY_DATE":    before.StartedAt.Add(7 * 24 * time.Hour).UTC().Format("January 2, 2006"),
			}
			if payload.To != tc.email || payload.From != "Keysy <notifications@mail.keysy.net>" || payload.Subject != tc.inviterName+" invited you to Acme" ||
				payload.Template.ID != "invitation" || !maps.Equal(payload.Template.Variables, want) {
				t.Fatalf("payload=%+v", payload)
			}
			if n := sends(t); n != 1 {
				t.Fatalf("sends = %d, want 1", n)
			}
		})
	}

	for _, tc := range []struct {
		name, callerID, orgID, invitationID, setup string
		wantErr                                    error
	}{
		{name: "not a member", callerID: outsider, orgID: acme, invitationID: devInvite, wantErr: ErrOrgNotFound},
		{name: "caller scheduled for deletion", callerID: gone, orgID: acme, invitationID: devInvite, wantErr: ErrOrgNotFound},
		{name: "missing invitation", callerID: owner, orgID: acme, invitationID: missing, wantErr: ErrInvitationNotFound},
		{name: "invitation of another org", callerID: owner, orgID: acme, invitationID: elsewhere, wantErr: ErrInvitationNotFound},
		{name: "developer and a missing invitation", callerID: developer, orgID: acme, invitationID: missing, wantErr: ErrInvitationNotFound},
		{name: "developer", callerID: developer, orgID: acme, invitationID: devInvite, wantErr: ErrForbidden},
		{name: "admin and an admin invitation", callerID: admin, orgID: acme, invitationID: adminInv, wantErr: ErrForbidden},
		{name: "admin and an expired admin invitation", callerID: admin, orgID: acme, invitationID: expiredAdm, wantErr: ErrForbidden},
		{name: "expired", callerID: owner, orgID: acme, invitationID: expired, wantErr: ErrInvitationExpired},
		{name: "sent less than 24 hours ago", callerID: owner, orgID: acme, invitationID: recent, wantErr: ErrResendTooSoon},
		{name: "org window full", callerID: owner, orgID: acme, invitationID: devInvite, wantErr: ErrLimitReached,
			setup: `UPDATE public.orgs SET invitation_window_started_at = now() - interval '1 hour', invitation_window_sends = 50`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reset(t, tc.setup)
			before := read(t, tc.invitationID)
			beforeSends := sends(t)
			if err := store.Resend(ctx, tc.callerID, tc.orgID, tc.invitationID); !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if after := read(t, tc.invitationID); after != before {
				t.Fatalf("row = %+v, want %+v", after, before)
			}
			if n := count(t, `SELECT count(*) FROM public.outbox`); n != 0 || sends(t) != beforeSends {
				t.Fatalf("outbox rows = %d, sends = %d; want 0, %d", n, sends(t), beforeSends)
			}
		})
	}

	t.Run("two resends at the same time", func(t *testing.T) {
		reset(t, "")
		// The blocker holds the invitation row, so both requests stop at the update, then run one after the other.
		blocker := db.Begin()
		if err := blocker.Exec(`SELECT 1 FROM public.invitations WHERE id = ? FOR UPDATE`, devInvite).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		results := make([]error, 2)
		var wg sync.WaitGroup
		for i, caller := range []string{owner, admin} {
			wg.Add(1)
			go func() { defer wg.Done(); results[i] = store.Resend(ctx, caller, acme, devInvite) }()
		}
		for deadline := time.Now().Add(5 * time.Second); count(t, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`) < 2; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				blocker.Rollback()
				t.Fatal("the requests did not wait for the invitation lock")
			}
		}
		if err := blocker.Commit().Error; err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if !(results[0] == nil && errors.Is(results[1], ErrResendTooSoon) || results[1] == nil && errors.Is(results[0], ErrResendTooSoon)) {
			t.Fatalf("results: %v, %v", results[0], results[1])
		}
		if n := count(t, `SELECT count(*) FROM public.outbox`); n != 1 || sends(t) != 1 {
			t.Fatalf("outbox rows = %d, sends = %d; want 1, 1", n, sends(t))
		}
	})

	t.Run("role change during a resend", func(t *testing.T) {
		reset(t, "")
		// The Owner changes an admin invitation to developer while the admin resends it.
		// The resend waits for the change and decides from the new role.
		blocker := db.Begin()
		if err := blocker.Exec(`UPDATE public.invitations SET role = 'developer' WHERE id = ?`, adminInv).Error; err != nil {
			blocker.Rollback()
			t.Fatal(err)
		}
		result := make(chan error, 1)
		go func() { result <- store.Resend(ctx, admin, acme, adminInv) }()
		for deadline := time.Now().Add(5 * time.Second); count(t, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`) < 1; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				blocker.Rollback()
				t.Fatalf("the resend did not wait for the invitation lock: %v", <-result)
			}
		}
		if err := blocker.Commit().Error; err != nil {
			t.Fatal(err)
		}
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if n := count(t, `SELECT count(*) FROM public.outbox`); n != 1 || sends(t) != 1 {
			t.Fatalf("outbox rows = %d, sends = %d; want 1, 1", n, sends(t))
		}
	})
}
