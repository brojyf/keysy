package org

import (
	"context"
	"testing"

	"github.com/brojyf/keysy/api/internal/pgtest"
)

func TestInvitationCleanupWaitsForOrgDeletionPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const orgID = "20000000-0000-0000-0000-000000000001"
	const laterOrgID = "20000000-0000-0000-0000-000000000002"
	for _, query := range []string{
		"INSERT INTO public.orgs (id, name) VALUES ('" + laterOrgID + "', 'Later org'), ('" + orgID + "', 'Org')",
		"INSERT INTO public.invitations (org_id, email, role, started_at, invited_by_email) SELECT id, 'old@example.com', 'developer', now() - interval '38 days', 'owner@example.com' FROM public.orgs",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	var command string
	if err := db.Raw("SELECT command FROM cron.job WHERE jobname = 'delete-old-invitations'").Scan(&command).Error; err != nil {
		t.Fatal(err)
	}
	pgtest.WaitsWithoutLocking(t, db, pgtest.LockOrder{
		Parent:      "SELECT 1 FROM public.orgs WHERE id = '" + orgID + "' FOR UPDATE",
		Child:       "SELECT 1 FROM public.invitations WHERE org_id = '" + orgID + "' FOR UPDATE NOWAIT",
		LaterParent: "SELECT 1 FROM public.orgs WHERE id = '" + laterOrgID + "' FOR UPDATE NOWAIT",
		Finish:      "DELETE FROM public.orgs WHERE id = '" + orgID + "'",
		Run:         func(ctx context.Context) error { return db.WithContext(ctx).Exec(command).Error },
	})
}
