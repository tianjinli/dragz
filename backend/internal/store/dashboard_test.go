package store

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// The member total always follows the current tenant, super admin included, so
// it matches the member list. sqlmock pins both the summary scope and the
// membership count argument so a future refactor cannot fall back to a global
// count.
func TestDashboardSummaryScope(t *testing.T) {
	cases := []struct {
		name       string
		allTenants bool
		wantScope  sql.NullInt64
		wantUsers  int64
	}{
		{"tenant uses its own id", false, sql.NullInt64{Int64: 7, Valid: true}, 9},
		// Super admins keep the platform-wide session scope, but the member
		// total still comes from the current tenant's member list.
		{"super admin keeps tenant member total", true, sql.NullInt64{}, 13},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("sqlmock: %v", err)
			}
			defer db.Close()

			mock.ExpectQuery(`name: GetDashboardSummary`).
				WithArgs(tc.wantScope, uint64(42)).
				WillReturnRows(sqlmock.NewRows([]string{
					"users", "enabled_users", "online_sessions", "departments",
					"roles", "files", "storage_bytes", "unread_notices",
					"unread_notifications", "today_logins", "today_failures",
				}).AddRow(9, 8, 3, 2, 4, 1, 1024, 0, 0, 5, 1))
			mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member`).
				WithArgs(uint64(7)).
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(tc.wantUsers))
			mock.ExpectQuery(`name: ListLoginTrendLast7Days`).
				WillReturnRows(sqlmock.NewRows([]string{"date", "success", "count"}))

			repo := NewAuthRepository(&DB{DB: db})

			summary, _, err := repo.Dashboard(context.Background(), 42, 7, tc.allTenants)
			if err != nil {
				t.Fatalf("Dashboard: %v", err)
			}
			if summary.Users != tc.wantUsers || summary.OnlineSessions != 3 {
				t.Fatalf("summary = %+v, want users=%d online=3", summary, tc.wantUsers)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("sql expectations: %v", err)
			}
		})
	}
}

func TestDashboardRecentLogins(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	created := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`DISTINCT ON \(lower\(l\.username\)\)`).
		WithArgs(8).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "username", "display_name", "ip", "created_at",
		}).AddRow(int64(3), "alice", "Alice", "1.1.1.1", created))

	repo := NewAuthRepository(&DB{DB: db})
	items, err := repo.DashboardRecentLogins(context.Background(), 8)
	if err != nil {
		t.Fatalf("DashboardRecentLogins: %v", err)
	}
	if len(items) != 1 || items[0].Username != "alice" || items[0].DisplayName != "Alice" {
		t.Fatalf("items = %+v", items)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardLastLogin(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	created := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	mock.ExpectQuery(`l\.user_id = \$1`).
		WithArgs(uint64(42)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "username", "display_name", "ip", "created_at",
		}).AddRow(int64(9), "bob", "Bob", "2.2.2.2", created))

	repo := NewAuthRepository(&DB{DB: db})
	item, err := repo.DashboardLastLogin(context.Background(), 42)
	if err != nil {
		t.Fatalf("DashboardLastLogin: %v", err)
	}
	if item == nil || item.Username != "bob" || item.IP != "2.2.2.2" {
		t.Fatalf("item = %+v", item)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDashboardLastLoginEmpty(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(`l\.user_id = \$1`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "username", "display_name", "ip", "created_at",
		}))

	repo := NewAuthRepository(&DB{DB: db})
	item, err := repo.DashboardLastLogin(context.Background(), 7)
	if err != nil {
		t.Fatalf("DashboardLastLogin: %v", err)
	}
	if item != nil {
		t.Fatalf("item = %+v, want nil", item)
	}
	if got, err := repo.DashboardLastLogin(context.Background(), 0); err != nil || got != nil {
		t.Fatalf("zero userID = (%v, %v), want (nil, nil)", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
