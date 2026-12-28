package auditlog

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brojyf/keysy/api/internal/pgtest"
	"github.com/google/uuid"
)

func TestListEventsFiltersPostgres(t *testing.T) {
	db := pgtest.Open(t)
	const otherOrg = "20000000-0000-0000-0000-000000000002"
	const first = "30000000-0000-0000-0000-000000000001"
	const second = "30000000-0000-0000-0000-000000000002"
	const third = "30000000-0000-0000-0000-000000000003"
	target := "Member_@example.com"
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.FixedZone("offset", 3600))
	end := at.Add(time.Hour)
	if err := db.Exec("INSERT INTO public.orgs (id, name) VALUES (?, 'Org'), (?, 'Other')", testOrg, otherOrg).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id, org, action, actor string
		at                     time.Time
		target                 *string
	}{
		{first, testOrg, "member_joined", `Alice%_\@example.com`, at, &target},
		{second, testOrg, "member_left", "bob@example.com", at, nil},
		{third, testOrg, "member_removed", "carol@example.com", end, nil},
		{uuid.NewString(), otherOrg, "member_joined", `Alice%_\@example.com`, at, &target},
	} {
		if err := db.Exec(`INSERT INTO public.audit_events (id, org_id, occurred_at, action, actor_email, target, details)
			VALUES (?, ?, ?, ?, ?, ?, '{"role":"developer","member_email":"decoy@example.com"}')`,
			row.id, row.org, row.at, row.action, row.actor, row.target).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := Store{DB: db}
	for _, tc := range []struct {
		name string
		f    filters
		ids  []string
	}{
		{"ordering and org isolation", filters{}, []string{third, second, first}},
		{"actor ignores case", filters{Actor: "ALICE"}, []string{first}},
		{"actor ignores target", filters{Actor: "MEMBER"}, nil},
		{"actor matches literal percent", filters{Actor: "%"}, []string{first}},
		{"actor matches literal underscore", filters{Actor: "_"}, []string{first}},
		{"actor matches literal backslash", filters{Actor: `\`}, []string{first}},
		{"q matches actor", filters{Query: "CAROL"}, []string{third}},
		{"q matches target", filters{Query: "MEMBER_@"}, []string{first}},
		{"q ignores details", filters{Query: "DECOY@"}, nil},
		{"q matches literal percent", filters{Query: "%"}, []string{first}},
		{"q matches literal underscore", filters{Query: "_"}, []string{first}},
		{"q matches literal backslash", filters{Query: `\`}, []string{first}},
		{"action", filters{Action: "member_left"}, []string{second}},
		{"from inclusive and to exclusive", filters{From: &at, To: &end}, []string{second, first}},
		{"combined", filters{Actor: "alice", Query: "member", Action: "member_left"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := store.ListEvents(context.Background(), uuid.MustParse(testOrg), tc.f)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, e := range result.Events {
				ids = append(ids, e.ID)
				if e.ID == first && (e.Target == nil || *e.Target != target || e.OccurredAt != "2026-01-01T11:00:00Z" || string(e.Details["role"]) != `"developer"`) {
					t.Fatalf("unexpected join event: %+v", e)
				}
				if e.ID == second && e.Target != nil {
					t.Fatalf("target = %q, want null", *e.Target)
				}
			}
			if !slices.Equal(ids, tc.ids) || result.Total != len(tc.ids) || result.TotalCapped || result.NextCursor != nil {
				t.Fatalf("page=%+v want ids=%v", result, tc.ids)
			}
		})
	}
}

func TestListEventsFindsMovesByDestinationPostgres(t *testing.T) {
	db := pgtest.Open(t)
	if err := db.Exec("INSERT INTO public.orgs (id, name) VALUES (?, 'Org')", testOrg).Error; err != nil {
		t.Fatal(err)
	}
	const id = "30000000-0000-0000-0000-000000000001"
	if err := db.Exec(`INSERT INTO public.audit_events (id, org_id, action, actor_email, target, details)
		VALUES (?, ?, 'secret_moved', 'actor@example.com', 'source', '{"keys":["DECOY"],"to":"production/work_er"}')`, id, testOrg).Error; err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query string
		total int
	}{{"WORK_ER", 1}, {"source", 1}, {"work%", 0}, {"prod_ction", 0}, {"DECOY", 0}} {
		result, err := (Store{DB: db}).ListEvents(context.Background(), uuid.MustParse(testOrg), filters{Query: tc.query, Action: "secret_moved"})
		if err != nil || result.Total != tc.total || len(result.Events) != tc.total {
			t.Fatalf("q=%s: page=%+v err=%v", tc.query, result, err)
		}
	}
}

func TestListEventsPagingPostgres(t *testing.T) {
	db := pgtest.Open(t)
	if err := db.Exec("INSERT INTO public.orgs (id, name) VALUES (?, 'Org')", testOrg).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO public.audit_events (id, org_id, occurred_at, action, actor_email, details)
		SELECT ('30000000-0000-0000-0000-' || lpad(n::text, 12, '0'))::uuid, ?, '2026-01-01T01:00:00.123456+01:00',
			CASE WHEN n <= 23 THEN 'member_joined' ELSE 'member_left' END, 'actor@example.com', '{}'
		FROM generate_series(1, 100) AS n`, testOrg).Error; err != nil {
		t.Fatal(err)
	}
	store := Store{DB: db}
	ctx := context.Background()
	org := uuid.MustParse(testOrg)
	result, err := store.ListEvents(ctx, org, filters{})
	if err != nil || result.Total != 100 || result.TotalCapped {
		t.Fatalf("100 rows: page=%+v err=%v", result, err)
	}
	if err := db.Exec(`INSERT INTO public.audit_events (org_id, action, actor_email, details)
		VALUES (?, 'member_left', 'actor@example.com', '{}')`, testOrg).Error; err != nil {
		t.Fatal(err)
	}
	result, err = store.ListEvents(ctx, org, filters{})
	if err != nil || result.Total != 100 || !result.TotalCapped {
		t.Fatalf("101 rows: page=%+v err=%v", result, err)
	}

	f := filters{Action: "member_joined"}
	for n := 0; n < 3; n++ {
		result, err := store.ListEvents(ctx, org, f)
		if err != nil || result.Total != 23 || result.TotalCapped || len(result.Events) != min(10, 23-10*n) || (result.NextCursor != nil) != (n < 2) {
			t.Fatalf("page %d: %+v err=%v", n, result, err)
		}
		for i, e := range result.Events {
			want := fmt.Sprintf("30000000-0000-0000-0000-%012d", 23-10*n-i)
			if e.ID != want || e.OccurredAt != "2026-01-01T00:00:00.123456Z" {
				t.Fatalf("page %d event %d: %+v want id=%s", n, i, e, want)
			}
		}
		if result.NextCursor != nil {
			var ok bool
			f.After, ok = decodeCursor(*result.NextCursor)
			last := result.Events[len(result.Events)-1]
			if !ok || f.After.ID.String() != last.ID || f.After.OccurredAt.Format(time.RFC3339Nano) != last.OccurredAt {
				t.Fatalf("page %d cursor=%+v ok=%v", n, f.After, ok)
			}
		}
	}
}
