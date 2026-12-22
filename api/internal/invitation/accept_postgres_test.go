package invitation

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/brojyf/keysy/api/internal/org"
	"github.com/brojyf/keysy/api/internal/pgtest"
)

func TestStoreAcceptPostgres(t *testing.T) {
	db := pgtest.Open(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	const user = "10000000-0000-0000-0000-000000000001"
	const other = "10000000-0000-0000-0000-000000000002"
	const gone = "10000000-0000-0000-0000-000000000003"
	const orgID = "20000000-0000-0000-0000-000000000001"
	const pending = "30000000-0000-0000-0000-000000000001"
	const expired = "30000000-0000-0000-0000-000000000002"
	const deleted = "30000000-0000-0000-0000-000000000003"
	const existing = "30000000-0000-0000-0000-000000000004"
	const missing = "30000000-0000-0000-0000-000000000009"
	if err := tx.Exec(`INSERT INTO auth.users (id, email) VALUES
 ('10000000-0000-0000-0000-000000000001', 'Sam@example.com'),
 ('10000000-0000-0000-0000-000000000002', 'other@example.com'),
 ('10000000-0000-0000-0000-000000000003', 'gone@example.com');
 UPDATE public.profiles SET email = 'Sam@example.com' WHERE id = '10000000-0000-0000-0000-000000000001';
 UPDATE public.profiles SET deleted_at = now() WHERE id = '10000000-0000-0000-0000-000000000003';
 INSERT INTO public.orgs (id,name) VALUES ('20000000-0000-0000-0000-000000000001','Acme');
 INSERT INTO public.invitations (id,org_id,email,role,started_at,last_sent_at,invited_by_email) VALUES
 ('30000000-0000-0000-0000-000000000001','20000000-0000-0000-0000-000000000001','sam@example.com','admin',now(),now(),'owner@example.com'),
 ('30000000-0000-0000-0000-000000000002','20000000-0000-0000-0000-000000000001','sam2@example.com','developer',now()-interval '7 days',now()-interval '7 days','owner@example.com'),
 ('30000000-0000-0000-0000-000000000003','20000000-0000-0000-0000-000000000001','gone@example.com','developer',now(),now(),'owner@example.com'),
 ('30000000-0000-0000-0000-000000000004','20000000-0000-0000-0000-000000000001','other@example.com','developer',now(),now(),'owner@example.com');
 INSERT INTO public.members (org_id,user_id,role) VALUES ('20000000-0000-0000-0000-000000000001','10000000-0000-0000-0000-000000000002','admin');`).Error; err != nil {
		t.Fatal(err)
	}
	store := Store{DB: tx}
	ctx := context.Background()
	// Set the profile email to match the exact expiry boundary in this transaction.
	if err := tx.Exec(`UPDATE public.profiles SET email='sam2@example.com' WHERE id=?`, user).Error; err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, caller, invitation string
		want                     error
	}{
		{"expired at boundary", user, expired, ErrInvitationNotFound}, {"another user", user, existing, ErrInvitationNotFound},
		{"missing", user, missing, ErrInvitationNotFound}, {"deleting", gone, deleted, org.ErrAccountDeleting},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := store.Accept(ctx, tc.caller, tc.invitation)
			if got != (org.Membership{}) || !errors.Is(err, tc.want) {
				t.Fatalf("got %+v, %v", got, err)
			}
			var invitations, members, events int64
			tx.Raw(`SELECT count(*) FROM public.invitations`).Scan(&invitations)
			tx.Raw(`SELECT count(*) FROM public.members`).Scan(&members)
			if err := tx.Raw(`SELECT count(*) FROM public.audit_events`).Scan(&events).Error; err != nil {
				t.Fatal(err)
			}
			if invitations != 4 || members != 1 || events != 0 {
				t.Fatalf("invitations=%d members=%d events=%d", invitations, members, events)
			}
		})
	}
	if err := tx.Exec(`UPDATE public.profiles SET email='Sam@example.com' WHERE id=?`, user).Error; err != nil {
		t.Fatal(err)
	}
	got, err := store.Accept(ctx, user, pending)
	if err != nil || got != (org.Membership{ID: orgID, Name: "Acme", Role: "admin", MemberCount: 2}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	var role string
	tx.Raw(`SELECT role FROM public.members WHERE org_id=? AND user_id=?`, orgID, user).Scan(&role)
	if role != "admin" {
		t.Fatalf("role=%q", role)
	}
	var count int64
	tx.Raw(`SELECT count(*) FROM public.invitations WHERE id=?`, pending).Scan(&count)
	if count != 0 {
		t.Fatal("invitation remains")
	}
	var rows []string
	if err := tx.Raw(`SELECT (to_jsonb(audit_events) - 'id' - 'occurred_at')::text FROM public.audit_events`).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("audit events=%v, want one row", rows)
	}
	var event map[string]any
	if err := json.Unmarshal([]byte(rows[0]), &event); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"org_id": orgID, "action": "member_joined", "actor_email": "owner@example.com", "target": "Sam@example.com", "details": map[string]any{"role": "admin"}}
	if !reflect.DeepEqual(event, want) {
		t.Fatalf("event=%v, want %v", event, want)
	}
	if _, err := store.Accept(ctx, user, pending); !errors.Is(err, ErrInvitationNotFound) {
		t.Fatalf("repeat: %v", err)
	}
	got, err = store.Accept(ctx, other, existing)
	if err != nil || got != (org.Membership{ID: orgID, Name: "Acme", Role: "admin", MemberCount: 2}) {
		t.Fatalf("existing member: %+v %v", got, err)
	}
	tx.Raw(`SELECT count(*) FROM public.invitations WHERE id=?`, existing).Scan(&count)
	if count != 0 {
		t.Fatal("existing member invitation remains")
	}
	if err := tx.Raw(`SELECT count(*) FROM public.audit_events`).Scan(&count).Error; err != nil || count != 1 {
		t.Fatalf("audit event count=%d err=%v", count, err)
	}
	if err := tx.Raw(`SELECT count(*) FROM public.outbox`).Scan(&count).Error; err != nil || count != 0 {
		t.Fatalf("outbox count=%d err=%v", count, err)
	}
	tx.Raw(`SELECT role FROM public.members WHERE org_id=? AND user_id=?`, orgID, other).Scan(&role)
	if role != "admin" {
		t.Fatalf("existing role=%q", role)
	}
}
