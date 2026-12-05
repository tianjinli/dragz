package store

import (
	"context"
	"database/sql"
	"testing"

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
