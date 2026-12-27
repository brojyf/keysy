package profile

import (
	"context"
	"testing"

	"github.com/brojyf/keysy/api/internal/pgtest"
)

func TestIdleSessionCleanupWaitsForAccountDeletionPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const id = "10000000-0000-0000-0000-000000000001"
	const laterID = "10000000-0000-0000-0000-000000000002"
	for _, query := range []string{
		"INSERT INTO auth.users (id, email) VALUES ('" + laterID + "', 'later@example.com'), ('" + id + "', 'idle@example.com')",
		"INSERT INTO auth.sessions (id, user_id, created_at) SELECT gen_random_uuid(), id, now() - interval '31 days' FROM auth.users",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	pgtest.WaitsWithoutLocking(t, db, pgtest.LockOrder{
		Parent:      "SELECT 1 FROM public.profiles WHERE id = '" + id + "' FOR UPDATE",
		Child:       "SELECT 1 FROM auth.sessions WHERE user_id = '" + id + "' FOR UPDATE NOWAIT",
		LaterParent: "SELECT 1 FROM public.profiles WHERE id = '" + laterID + "' FOR UPDATE NOWAIT",
		Finish:      "SELECT public.revoke_all_user_sessions('" + id + "')",
		Run: func(ctx context.Context) error {
			return db.WithContext(ctx).Exec("SELECT public.delete_idle_sessions()").Error
		},
	})
}
