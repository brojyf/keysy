package secret

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStoreMovePostgres(t *testing.T) {
	db := openSeeded(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	seed := func(t *testing.T, folder string, keys ...string) {
		t.Helper()
		changes := make([]Change, len(keys))
		for i, key := range keys {
			changes[i] = Change{Key: key, Value: value("v-" + key)}
		}
		if err := (Store{DB: db, KMS: &fakeKMS{}}).Save(ctx, "req-1", ownerID, orgID, SaveRequest{Folder: folder, Changes: changes}); err != nil {
			t.Fatal(err)
		}
	}
	emptyFolder := func(t *testing.T, folder string) {
		t.Helper()
		seed(t, folder, "SEED")
		if err := (Store{DB: db}).Save(ctx, "req-1", ownerID, orgID, SaveRequest{Folder: folder, Changes: []Change{{Key: "SEED", Delete: true}}}); err != nil {
			t.Fatal(err)
		}
	}
	settle := func(t *testing.T) {
		t.Helper()
		if err := db.Exec("DELETE FROM public.audit_events").Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("UPDATE public.folders SET updated_at = ?", old).Error; err != nil {
			t.Fatal(err)
		}
	}
	reset := func(t *testing.T) {
		t.Helper()
		if err := db.Exec("DELETE FROM public.folders").Error; err != nil {
			t.Fatal(err)
		}
	}
	rows := func(t *testing.T) []stored {
		t.Helper()
		var result []stored
		if err := db.Raw(`SELECT secrets.id, folders.path AS folder, secrets.key, secrets.value_ciphertext AS ciphertext, secrets.wrapped_dek
			FROM public.secrets JOIN public.folders ON folders.id = secrets.folder_id
			ORDER BY folders.path COLLATE "C", secrets.key COLLATE "C"`).Scan(&result).Error; err != nil {
			t.Fatal(err)
		}
		return result
	}
	keys := func(t *testing.T) string {
		t.Helper()
		var result []string
		for _, r := range rows(t) {
			result = append(result, r.Folder+"/"+r.Key)
		}
		return strings.Join(result, ",")
	}
	updated := func(t *testing.T) []string {
		t.Helper()
		var paths []string
		if err := db.Raw(`SELECT path FROM public.folders WHERE updated_at > ? ORDER BY path COLLATE "C"`, old).Scan(&paths).Error; err != nil {
			t.Fatal(err)
		}
		return paths
	}
	move := func(caller, org, folder, toFolder string, moved ...string) error {
		return Store{DB: db}.Move(ctx, caller, org, MoveRequest{Keys: moved, Folder: folder, ToFolder: toFolder})
	}
	event := func(t *testing.T, folder, details string) map[string]any {
		t.Helper()
		var want map[string]any
		if err := json.Unmarshal([]byte(`{"org_id":"`+orgID+`","action":"secret_moved","actor_email":"admin@example.com","target":"`+folder+`","details":`+details+`}`), &want); err != nil {
			t.Fatal(err)
		}
		return want
	}

	for _, tc := range []struct {
		name, want, details string
		moved               []string
	}{
		{"one", "api/B,worker/A,worker/C", `{"keys":["A"],"to":"worker"}`, []string{"A"}},
		{"many", "worker/A,worker/B,worker/C", `{"keys":["B","A"],"to":"worker"}`, []string{"B", "A"}},
	} {
		t.Run("move "+tc.name+" and back", func(t *testing.T) {
			reset(t)
			seed(t, "api", "A", "B")
			seed(t, "worker", "C")
			seed(t, "zed", "D")
			settle(t)
			before := rows(t)
			if err := move(adminID, orgID, "api", "worker", tc.moved...); err != nil {
				t.Fatal(err)
			}
			if got := keys(t); got != tc.want+",zed/D" {
				t.Fatalf("keys = %s", got)
			}
			for _, b := range before {
				if !slices.ContainsFunc(rows(t), func(a stored) bool {
					return a.ID == b.ID && a.Key == b.Key && reflect.DeepEqual(a.Ciphertext, b.Ciphertext) && reflect.DeepEqual(a.WrappedDEK, b.WrappedDEK)
				}) {
					t.Fatalf("secret %s changed", b.Key)
				}
			}
			if got := updated(t); !slices.Equal(got, []string{"api", "worker"}) {
				t.Fatalf("updated folders = %v", got)
			}
			if got, want := auditEvents(t, db), []map[string]any{event(t, "api", tc.details)}; !reflect.DeepEqual(got, want) {
				t.Fatalf("events = %v, want %v", got, want)
			}
			if err := move(adminID, orgID, "worker", "api", tc.moved...); err != nil {
				t.Fatal(err)
			}
			if after := rows(t); !reflect.DeepEqual(after, before) {
				t.Fatalf("rows = %+v, want %+v", after, before)
			}
		})
	}

	t.Run("the last secret moves to a subfolder and back", func(t *testing.T) {
		reset(t)
		emptyFolder(t, "a/b")
		seed(t, "a", "A")
		settle(t)
		if err := move(adminID, orgID, "a", "a/b", "A"); err != nil {
			t.Fatal(err)
		}
		if got := keys(t); got != "a/b/A" {
			t.Fatalf("keys = %s", got)
		}
		if err := move(adminID, orgID, "a/b", "a", "A"); err != nil {
			t.Fatal(err)
		}
		if got := keys(t); got != "a/A" {
			t.Fatalf("keys = %s", got)
		}
	})

	t.Run("failures write nothing", func(t *testing.T) {
		reset(t)
		emptyFolder(t, "a/b")
		emptyFolder(t, "parent")
		emptyFolder(t, "empty")
		seed(t, "a", "A", "B")
		seed(t, "parent/child", "P", "Q")
		seed(t, "clash", "A", "B")
		settle(t)
		before := rows(t)
		for _, tc := range []struct {
			name, caller, org, folder, to string
			moved                         []string
			want                          error
		}{
			{"missing key", adminID, orgID, "a", "empty", []string{"A", "MISSING"}, ErrSecretNotFound},
			{"missing source folder", adminID, orgID, "nowhere", "empty", []string{"A"}, ErrSecretNotFound},
			{"missing target folder", adminID, orgID, "a", "nowhere", []string{"A"}, ErrFolderNotFound},
			{"key clash", adminID, orgID, "a", "clash", []string{"B", "A"}, ErrSecretKeyExists},
			{"parent keeps secrets", adminID, orgID, "a", "a/b", []string{"A"}, ErrParentHasSecrets},
			{"target holds folders", adminID, orgID, "parent/child", "parent", []string{"P"}, ErrFolderHasChildren},
			{"developer", devID, orgID, "a", "empty", []string{"A"}, ErrForbidden},
			{"non-member", otherID, orgID, "a", "empty", []string{"A"}, ErrOrgNotFound},
			{"deleted profile", deletedID, orgID, "a", "empty", []string{"A"}, ErrOrgNotFound},
			{"missing org", ownerID, missingID, "a", "empty", []string{"A"}, ErrOrgNotFound},
			{"another org's folders", otherID, "20000000-0000-0000-0000-000000000002", "a", "empty", []string{"A"}, ErrSecretNotFound},
		} {
			t.Run(tc.name, func(t *testing.T) {
				err := move(tc.caller, tc.org, tc.folder, tc.to, tc.moved...)
				if !errors.Is(err, tc.want) {
					t.Fatalf("err = %v, want %v", err, tc.want)
				}
				var clash keyClashError
				if errors.As(err, &clash) && !slices.Equal(clash.keys, []string{"A", "B"}) {
					t.Fatalf("clashing keys = %v", clash.keys)
				}
				if after := rows(t); !reflect.DeepEqual(after, before) {
					t.Fatalf("rows = %+v, want %+v", after, before)
				}
				if got := updated(t); len(got) != 0 {
					t.Fatalf("updated folders = %v", got)
				}
				if got := auditEvents(t, db); len(got) != 0 {
					t.Fatalf("events = %v", got)
				}
			})
		}
	})
}
