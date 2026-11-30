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
			var invitations, members, outbox int64
			tx.Raw(`SELECT count(*) FROM public.invitations`).Scan(&invitations)
			tx.Raw(`SELECT count(*) FROM public.members`).Scan(&members)
			tx.Raw(`SELECT count(*) FROM public.outbox`).Scan(&outbox)
			if invitations != 4 || members != 1 || outbox != 0 {
				t.Fatalf("invitations=%d members=%d outbox=%d", invitations, members, outbox)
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
	var rows []struct {
		Type    string
		Payload []byte
	}
	if err := tx.Raw(`SELECT type,payload FROM public.outbox`).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if len(rows) != 1 || rows[0].Type != "audit" {
		t.Fatalf("outbox=%v", rows)
	}
	if err := json.Unmarshal(rows[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"org_id": orgID, "action": "member_joined", "actor_email": "Sam@example.com", "details": map[string]any{"member_email": "Sam@example.com", "role": "admin", "invited_by_email": "owner@example.com"}}
	if !reflect.DeepEqual(payload, want) {
		t.Fatalf("payload=%v", payload)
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
	tx.Raw(`SELECT count(*) FROM public.outbox`).Scan(&count)
	if count != 1 {
		t.Fatalf("outbox count=%d", count)
	}
	tx.Raw(`SELECT role FROM public.members WHERE org_id=? AND user_id=?`, orgID, other).Scan(&role)
	if role != "admin" {
		t.Fatalf("existing role=%q", role)
	}
}
