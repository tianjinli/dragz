package store

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestListLoginLogsAppliesFiltersAndMapsDisplayNameAndLocation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectClose()

	createdFrom := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	createdTo := time.Date(2026, 11, 29, 23, 59, 59, 0, time.UTC)
	createdAt := time.Date(2026, 11, 29, 8, 30, 0, 0, time.UTC)
	failed := false
	username := sql.NullString{String: "%admin%", Valid: true}
	ip := sql.NullString{String: "%10.%", Valid: true}
	loginMethod := sql.NullString{String: "oauth:wechat", Valid: true}
	success := sql.NullBool{Bool: false, Valid: true}
	from := sql.NullTime{Time: createdFrom, Valid: true}
	to := sql.NullTime{Time: createdTo, Valid: true}

	mock.ExpectQuery(`COUNT\(\*\) FROM sys_login_log l`).
		WithArgs(nil, success, username, ip, loginMethod, from, to).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`FROM sys_login_log l[\s\S]+LEFT JOIN sys_user u`).
		WithArgs(int32(10), int32(10), nil, success, username, ip, loginMethod, from, to).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "username", "login_method", "success", "failure_reason",
			"ip", "location", "user_agent", "is_suspicious", "created_at", "nickname",
		}).AddRow(
			11, sql.NullInt64{Int64: 7, Valid: true}, "admin", "oauth:wechat", false,
			"errors.invalid_credentials", "10.0.0.8", "", "Mozilla/5.0", false, createdAt, "管理员",
		))

	repo := NewAuthRepository(&DB{DB: db})
	items, total, err := repo.ListLoginLogs(context.Background(), LoginLogFilter{
		Username: "admin", IP: "10.", LoginMethod: "oauth:wechat", Success: &failed,
		CreatedFrom: &createdFrom, CreatedTo: &createdTo, Page: 2, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("ListLoginLogs: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("got total=%d len=%d, want 1/1", total, len(items))
	}
	got := items[0]
	if got.Nickname != "管理员" || got.FailureReason != "errors.invalid_credentials" {
		t.Fatalf("unexpected row: %+v", got)
	}
	if got.LoginMethod != "oauth:wechat" {
		t.Fatalf("LoginMethod=%q, want oauth:wechat", got.LoginMethod)
	}
	if got.Location != "ipgeo.private" {
		t.Fatalf("Location=%q, want ipgeo.private", got.Location)
	}
	if got.Success || got.UserID == nil || *got.UserID != 7 {
		t.Fatalf("success/user mapping lost: %+v", got)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
