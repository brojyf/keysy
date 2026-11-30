package org

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func testStore(t *testing.T) (Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = db.Close()
	})
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	return Store{DB: gormDB}, mock
}

func TestStoreCreate(t *testing.T) {
	for _, scenario := range []string{"success", "org failure", "membership failure", "commit failure", "begin failure"} {
		t.Run(scenario, func(t *testing.T) {
			store, mock := testStore(t)
			failure := errors.New("database unavailable")
			begin := mock.ExpectBegin()
			if scenario == "begin failure" {
				begin.WillReturnError(failure)
			} else {
				mock.ExpectQuery(`SELECT 1 FROM public.profiles WHERE id = $1 AND deleted_at IS NULL FOR SHARE`).WithArgs("user-123").WillReturnRows(sqlmock.NewRows([]string{"?column?"}).AddRow(1))
				insert := mock.ExpectQuery(`INSERT INTO "public"."orgs" ("name") VALUES ($1) RETURNING "id"`).WithArgs("Platform")
				if scenario == "org failure" {
					insert.WillReturnError(failure)
					mock.ExpectRollback()
				} else {
					insert.WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("org-123"))
					membership := mock.ExpectExec(`INSERT INTO "public"."members" ("org_id","user_id","role") VALUES ($1,$2,$3)`).WithArgs("org-123", "user-123", "owner")
					if scenario == "membership failure" {
						membership.WillReturnError(failure)
						mock.ExpectRollback()
					} else {
						membership.WillReturnResult(sqlmock.NewResult(0, 1))
						commit := mock.ExpectCommit()
						if scenario == "commit failure" {
							commit.WillReturnError(failure)
						}
					}
				}
			}
			organization, err := store.Create(context.Background(), "user-123", "Platform")
			if scenario == "success" {
				if err != nil || organization != (Organization{ID: "org-123", Name: "Platform"}) {
					t.Fatalf("organization=%+v err=%v", organization, err)
				}
			} else if !errors.Is(err, failure) || organization != (Organization{}) {
				t.Fatalf("organization=%+v err=%v", organization, err)
			}
		})
	}
}

func TestStoreList(t *testing.T) {
	for _, scenario := range []string{"memberships", "empty", "database error"} {
		t.Run(scenario, func(t *testing.T) {
			store, mock := testStore(t)
			// The user filter enforces isolation. A second order key stabilizes duplicate names.
			query := mock.ExpectQuery(`SELECT orgs.id, orgs.name, members.role, (SELECT count(*) FROM public.members AS org_members WHERE org_members.org_id = orgs.id) AS member_count FROM public.orgs AS orgs JOIN public.members AS members ON members.org_id = orgs.id JOIN public.profiles AS caller_profile ON caller_profile.id = members.user_id AND caller_profile.deleted_at IS NULL WHERE members.user_id = $1 ORDER BY orgs.name ASC,orgs.id ASC`).WithArgs("user-123")
			want := []Membership{}
			failure := errors.New("database unavailable")
			if scenario == "database error" {
				query.WillReturnError(failure)
			} else {
				rows := sqlmock.NewRows([]string{"id", "name", "role", "member_count"})
				if scenario == "memberships" {
					rows.AddRow("org-1", "Platform", "owner", 2).AddRow("org-2", "Platform", "developer", 3).AddRow("org-3", "Services", "admin", 1)
					want = []Membership{{ID: "org-1", Name: "Platform", Role: "owner", MemberCount: 2}, {ID: "org-2", Name: "Platform", Role: "developer", MemberCount: 3}, {ID: "org-3", Name: "Services", Role: "admin", MemberCount: 1}}
				}
				query.WillReturnRows(rows)
			}
			memberships, err := store.List(context.Background(), "user-123")
			if scenario == "database error" {
				if !errors.Is(err, failure) {
					t.Fatal(err)
				}
			} else if err != nil || !reflect.DeepEqual(memberships, want) {
				t.Fatalf("memberships=%+v err=%v", memberships, err)
			}
		})
	}
}

func TestStoreCanceledContext(t *testing.T) {
	for _, operation := range []string{"create", "list", "delete"} {
		t.Run(operation, func(t *testing.T) {
			store, _ := testStore(t)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			var err error
			if operation == "create" {
				_, err = store.Create(ctx, "user-123", "Platform")
			} else if operation == "list" {
				_, err = store.List(ctx, "user-123")
			} else {
				_, err = store.Delete(ctx, "user-123", "org-123")
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("canceled request did not reach database context: %v", err)
			}
		})
	}
}

func TestStoreDelete(t *testing.T) {
	for _, scenario := range []string{"owner", "not owner or missing", "lock error", "database error", "outbox error", "commit error"} {
		t.Run(scenario, func(t *testing.T) {
			store, mock := testStore(t)
			failure := errors.New("database unavailable")
			mock.ExpectBegin()
			lock := mock.ExpectExec(`SELECT 1 FROM public.orgs WHERE id = $1 FOR UPDATE`).WithArgs("org-123")
			if scenario == "lock error" {
				lock.WillReturnError(failure)
				mock.ExpectRollback()
			} else {
				lock.WillReturnResult(sqlmock.NewResult(0, 1))
				exec := mock.ExpectExec(`DELETE FROM public.orgs AS orgs WHERE orgs.id = $1 AND EXISTS (SELECT 1 FROM public.members AS members WHERE members.org_id = orgs.id AND members.user_id = $2 AND members.role = 'owner')`).WithArgs("org-123", "user-123")
				if scenario == "database error" {
					exec.WillReturnError(failure)
					mock.ExpectRollback()
				} else if scenario == "not owner or missing" {
					exec.WillReturnResult(sqlmock.NewResult(0, 0))
					mock.ExpectCommit()
				} else {
					exec.WillReturnResult(sqlmock.NewResult(0, 1))
					if scenario == "outbox error" {
						mock.ExpectExec(`INSERT INTO public.outbox (type, payload) VALUES ('audit', jsonb_build_object(
							'org_id', CAST($1 AS text), 'action', 'org_deleted'))`).
							WithArgs("org-123").WillReturnError(failure)
						mock.ExpectRollback()
					} else {
						mock.ExpectExec(`INSERT INTO public.outbox (type, payload) VALUES ('audit', jsonb_build_object(
							'org_id', CAST($1 AS text), 'action', 'org_deleted'))`).
							WithArgs("org-123").WillReturnResult(sqlmock.NewResult(0, 1))
						commit := mock.ExpectCommit()
						if scenario == "commit error" {
							commit.WillReturnError(failure)
						}
					}
				}
			}
			deleted, err := store.Delete(context.Background(), "user-123", "org-123")
			if scenario != "owner" && scenario != "not owner or missing" {
				if !errors.Is(err, failure) || deleted {
					t.Fatalf("deleted=%v err=%v", deleted, err)
				}
			} else if err != nil || deleted != (scenario == "owner") {
				t.Fatalf("deleted=%v err=%v", deleted, err)
			}
		})
	}
}

func TestStoreRename(t *testing.T) {
	for _, scenario := range []string{"owner", "not owner, missing, or deleted", "database error"} {
		t.Run(scenario, func(t *testing.T) {
			store, mock := testStore(t)
			failure := errors.New("database unavailable")
			exec := mock.ExpectExec(`UPDATE public.orgs SET name = $1 WHERE id = $2 AND EXISTS (SELECT 1 FROM public.members AS members
		WHERE members.org_id = orgs.id AND members.user_id = $3 AND members.role = 'owner')`).WithArgs("Platform", "org-123", "user-123")
			switch scenario {
			case "owner":
				exec.WillReturnResult(sqlmock.NewResult(0, 1))
			case "database error":
				exec.WillReturnError(failure)
			default:
				exec.WillReturnResult(sqlmock.NewResult(0, 0))
			}
			renamed, err := store.Rename(context.Background(), "user-123", "org-123", "Platform")
			if scenario == "database error" {
				if !errors.Is(err, failure) || renamed {
					t.Fatalf("renamed=%v err=%v", renamed, err)
				}
			} else if err != nil || renamed != (scenario == "owner") {
				t.Fatalf("renamed=%v err=%v", renamed, err)
			}
		})
	}
}
