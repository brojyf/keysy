package auditlog

import (
	"context"
	"github.com/brojyf/keysy/api/internal/pgtest"
	"testing"
)

func TestRolePostgres(t *testing.T) {
	db := pgtest.Open(t)
	if err := db.Exec(`INSERT INTO auth.users (id,email) VALUES
 ('10000000-0000-0000-0000-000000000001','one@example.com'),('10000000-0000-0000-0000-000000000002','two@example.com'),('10000000-0000-0000-0000-000000000003','three@example.com'),('10000000-0000-0000-0000-000000000004','four@example.com'),('10000000-0000-0000-0000-000000000005','five@example.com');
 UPDATE public.profiles SET deleted_at=now() WHERE id='10000000-0000-0000-0000-000000000005';
 INSERT INTO public.orgs (id,name) VALUES ('20000000-0000-0000-0000-000000000001','Org');
 INSERT INTO public.members (org_id,user_id,role) VALUES
 ('20000000-0000-0000-0000-000000000001','10000000-0000-0000-0000-000000000001','owner'),
 ('20000000-0000-0000-0000-000000000001','10000000-0000-0000-0000-000000000002','admin'),
 ('20000000-0000-0000-0000-000000000001','10000000-0000-0000-0000-000000000003','developer'),
 ('20000000-0000-0000-0000-000000000001','10000000-0000-0000-0000-000000000005','admin')`).Error; err != nil {
		t.Fatal(err)
	}
	store := Store{DB: db}
	for _, tc := range []struct{ user, org, want string }{{"10000000-0000-0000-0000-000000000001", testOrg, "owner"}, {"10000000-0000-0000-0000-000000000002", testOrg, "admin"}, {"10000000-0000-0000-0000-000000000003", testOrg, "developer"}, {"10000000-0000-0000-0000-000000000004", testOrg, ""}, {"10000000-0000-0000-0000-000000000005", testOrg, ""}, {"10000000-0000-0000-0000-000000000001", "20000000-0000-0000-0000-000000000099", ""}} {
		got, err := store.Role(context.Background(), tc.user, tc.org)
		if err != nil || got != tc.want {
			t.Fatalf("got=%s err=%v want=%s", got, err, tc.want)
		}
	}
	if err := db.Exec("DELETE FROM public.orgs WHERE id = ?", testOrg).Error; err != nil {
		t.Fatal(err)
	}
	got, err := store.Role(context.Background(), "10000000-0000-0000-0000-000000000001", testOrg)
	if err != nil || got != "" {
		t.Fatalf("deleted org: %s %v", got, err)
	}
}
