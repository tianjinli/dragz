package store

import (
	"context"
	"database/sql"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"

	"dragz-admin/backend/internal/pkg/ipgeo"
)

func TestListSessionsGroupsByUserAndSetsLastLogin(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectClose()

	created := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	lastUsed := time.Date(2026, 11, 29, 8, 30, 0, 0, time.UTC)
	expires := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`COUNT\(\*\) FROM`).
		WithArgs(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`DISTINCT ON \(rt\.user_id\)`).
		WithArgs(int32(20), int32(0), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "username", "display_name", "device_id", "device_name",
			"login_method", "ip", "user_agent", "expires_at", "last_used_at", "created_at", "token_count",
		}).AddRow(
			11, uint64(7), "admin", "管理员", "d1", "Chrome",
			"password", "10.0.0.8", "Mozilla/5.0", expires, lastUsed, created, uint64(3),
		))

	repo := NewAuthRepository(&DB{DB: db})
	items, total, err := repo.ListSessions(context.Background(), OnlineUserFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if total != 1 || len(items) != 1 {
		t.Fatalf("got total=%d len=%d, want 1/1", total, len(items))
	}
	got := items[0]
	if got.Username != "admin" || got.TokenCount != 3 {
		t.Fatalf("unexpected row: %+v", got)
	}
	if !got.LastLoginAt.Equal(lastUsed) {
		t.Fatalf("LastLoginAt=%v, want %v", got.LastLoginAt, lastUsed)
	}
	if got.Location != "ipgeo.private" {
		t.Fatalf("Location=%q, want ipgeo.private", got.Location)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestListSessionsAppliesUsernameAndPrivateLocationFilters(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectClose()

	created := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	lastUsed := time.Date(2026, 11, 29, 8, 30, 0, 0, time.UTC)
	expires := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	username := sql.NullString{String: "%admin%", Valid: true}
	locAny := sql.NullBool{Bool: true, Valid: true}
	locPrivate := sql.NullBool{Bool: true, Valid: true}

	mock.ExpectQuery(`COUNT\(\*\) FROM`).
		WithArgs(nil, username, nil, nil, nil, locAny, locPrivate, nil, nil, nil, nil, nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`DISTINCT ON \(rt\.user_id\)`).
		WithArgs(int32(20), int32(0), nil, username, nil, nil, nil, locAny, locPrivate, nil, nil, nil, nil, nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "username", "display_name", "device_id", "device_name",
			"login_method", "ip", "user_agent", "expires_at", "last_used_at", "created_at", "token_count",
		}).AddRow(
			11, uint64(7), "admin", "管理员", "d1", "Chrome",
			"password", "10.0.0.8", "Mozilla/5.0", expires, lastUsed, created, uint64(1),
		))

	repo := NewAuthRepository(&DB{DB: db})
	items, total, err := repo.ListSessions(context.Background(), OnlineUserFilter{
		Username: "admin", LocationKinds: []ipgeo.Kind{ipgeo.KindPrivate}, Page: 1, PageSize: 20,
	})
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].Username != "admin" {
		t.Fatalf("got total=%d items=%+v", total, items)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestListUserSessionsReturnsTokensForAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectClose()

	created := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	expires := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	mock.ExpectQuery(`CountSessionsByUser|rt\.user_id = \$1`).
		WithArgs(uint64(7), nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery(`ListSessionsByUser|ORDER BY COALESCE\(rt\.last_used_at, rt\.created_at\) DESC`).
		WithArgs(uint64(7), int32(20), int32(0), nil, nil).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "username", "display_name", "device_id", "device_name",
			"login_method", "ip", "user_agent", "expires_at", "last_used_at", "created_at",
		}).AddRow(
			11, uint64(7), "admin", "管理员", "d1", "Chrome",
			"password", "127.0.0.1", "Mozilla/5.0", expires, sql.NullTime{}, created,
		).AddRow(
			12, uint64(7), "admin", "管理员", "d2", "Edge",
			"password", "8.8.8.8", "Mozilla/5.0", expires, sql.NullTime{}, created,
		))

	repo := NewAuthRepository(&DB{DB: db})
	items, total, err := repo.ListUserSessions(context.Background(), 7, nil, "", 1, 20)
	if err != nil {
		t.Fatalf("ListUserSessions: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("got total=%d len=%d, want 2/2", total, len(items))
	}
	if items[0].Location != "ipgeo.loopback" {
		t.Fatalf("first Location=%q, want ipgeo.loopback", items[0].Location)
	}
	if items[1].Location != "" {
		t.Fatalf("public IP location should be empty, got %q", items[1].Location)
	}
	if !items[0].LastLoginAt.Equal(created) {
		t.Fatalf("LastLoginAt falls back to createdAt, got %v", items[0].LastLoginAt)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestRevokeSessionsBumpsEachAffectedUserOnce(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)

	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectQuery(`RevokeSessionsByIDs|id = ANY`).
		WithArgs("administrator_revoked", pq.Array([]uint64{11, 12, 13})).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id"}).
			AddRow(int64(11), uint64(7)).
			AddRow(int64(12), uint64(7)).
			AddRow(int64(13), uint64(9)))
	mock.ExpectExec(regexp.QuoteMeta(bumpTokenVersionSQL)).
		WithArgs(int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(bumpTokenVersionSQL)).
		WithArgs(int64(9)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	revoked, err := repo.RevokeSessions(context.Background(), []uint64{11, 12, 13}, "administrator_revoked")
	if err != nil {
		t.Fatalf("RevokeSessions: %v", err)
	}
	if revoked != 3 {
		t.Fatalf("revoked=%d, want 3", revoked)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
