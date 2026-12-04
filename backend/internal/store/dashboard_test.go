package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

// Dashboard user/session counters follow the current tenant; only a super
// admin keeps the platform-wide view. sqlmock pins the exact scope argument
// so a future refactor cannot silently fall back to global counts.
func TestDashboardSummaryScope(t *testing.T) {
	cases := []struct {
		name       string
		allTenants bool
		wantScope  sql.NullInt64
	}{
		{"tenant uses its own id", false, sql.NullInt64{Int64: 7, Valid: true}},
		{"super admin sees all tenants", true, sql.NullInt64{}},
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
			mock.ExpectQuery(`name: ListLoginTrendLast7Days`).
				WillReturnRows(sqlmock.NewRows([]string{"date", "success", "count"}))

			repo := NewAuthRepository(&DB{DB: db})
			summary, _, err := repo.Dashboard(context.Background(), 42, 7, tc.allTenants)
			if err != nil {
				t.Fatalf("Dashboard: %v", err)
			}
			if summary.Users != 9 || summary.OnlineSessions != 3 {
				t.Fatalf("summary = %+v, want users=9 online=3", summary)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("sql expectations: %v", err)
			}
		})
	}
}
