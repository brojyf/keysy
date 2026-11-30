package invitation

import (
	"context"
	"errors"
	"testing"

	"github.com/brojyf/keysy/api/internal/pgtest"
)

func TestStoreGetForInviteePostgres(t *testing.T) {
	db := pgtest.Open(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	const user = "10000000-0000-0000-0000-000000000001"
	const other = "10000000-0000-0000-0000-000000000002"
	const missingUser = "10000000-0000-0000-0000-000000000009"
	const pending = "30000000-0000-0000-0000-000000000001"
	const expired = "30000000-0000-0000-0000-000000000002"
	const missing = "30000000-0000-0000-0000-000000000009"
	if err := tx.Exec(`INSERT INTO auth.users (id, email) VALUES
 ('10000000-0000-0000-0000-000000000001', 'Sam@example.com'),
 ('10000000-0000-0000-0000-000000000002', 'other@example.com');
 UPDATE public.profiles SET email = 'Sam@example.com', deleted_at = now() WHERE id = '10000000-0000-0000-0000-000000000001';
 INSERT INTO public.orgs (id,name) VALUES ('20000000-0000-0000-0000-000000000001','Acme');
 INSERT INTO public.invitations (id,org_id,email,role,started_at,last_sent_at,invited_by_email) VALUES
 ('30000000-0000-0000-0000-000000000001','20000000-0000-0000-0000-000000000001','sam@example.com','admin',now(),now(),'owner@example.com'),
 ('30000000-0000-0000-0000-000000000002','20000000-0000-0000-0000-000000000001','sam2@example.com','developer',now()-interval '7 days',now()-interval '7 days','owner@example.com');`).Error; err != nil {
		t.Fatal(err)
	}
	store := Store{DB: tx}
	for _, tc := range []struct {
		name, caller, id string
		want             InviteeInvitation
		err              error
	}{
		{name: "matching deleted profile and mixed case", caller: user, id: pending, want: InviteeInvitation{ID: pending, OrgName: "Acme", Role: "admin", InvitedByEmail: "owner@example.com"}},
		{name: "other email", caller: other, id: pending, err: ErrInvitationAccountMismatch},
		{name: "missing profile", caller: missingUser, id: pending, err: ErrInvitationAccountMismatch},
		{name: "expired at boundary", caller: user, id: expired, err: ErrInvitationNotFound},
		{name: "missing", caller: user, id: missing, err: ErrInvitationNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := store.GetForInvitee(context.Background(), tc.caller, tc.id)
			if got != tc.want || !errors.Is(err, tc.err) {
				t.Fatalf("got %+v, %v; want %+v, %v", got, err, tc.want, tc.err)
			}
		})
	}
}
