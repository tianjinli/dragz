package httpapi

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
)

const markRotatedSQL = `UPDATE sys_refresh_token SET revoked_at = NOW(),
  revoke_reason = 'rotated', last_used_at = NOW()
WHERE id = $1 AND revoked_at IS NULL`

const insertRefreshSQL = `INSERT INTO sys_refresh_token
  (user_id, tenant_id, token_hash, family_id, device_id, device_name, ip, user_agent, expires_at,
   created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $1)
RETURNING id`

// Switch-tenant must rotate the caller's current refresh session into the
// target tenant. Inserting a second live row on every hop made online-session
// lists grow with each switch even when the user only belongs to a few tenants.
func TestSwitchTenantHandlerRotatesCurrentRefreshSession(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	storeDB := &store.DB{DB: db}
	tokens := security.NewTokenManager("01234567890123456789012345678901", "dragz-admin-test", 3600, 7200)
	refreshValue := "live-refresh-cookie"
	refreshHash := security.HashOpaqueToken(refreshValue)
	familyID := "family-switch-1"

	// Membership check (platformTx).
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`FROM sys_tenant_member m`).
		WithArgs(uint64(7), uint64(22)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name"}).AddRow(int64(22), "beta", "Beta"))
	mock.ExpectCommit()

	mock.ExpectQuery(`SELECT id, username`).
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "username", "password_hash", "nickname", "email", "mobile",
			"enabled", "is_super_admin", "must_change_password", "password_usable", "failed_login_count", "locked_until", "token_version", "avatar_file_id",
			"gender", "birthday", "bio", "created_at", "updated_at", "last_login_at", "password_changed_at",
		}).AddRow(
			int64(7), "alice", "hash", "Alice", "", "",
			true, false, int16(0), true, int32(0), nil, uint64(3), nil,
			int16(0), nil, "", time.Now(), time.Now(), nil, nil,
		))

	mock.ExpectQuery(`FROM sys_refresh_token rt`).
		WithArgs(refreshHash).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "tenant_id", "username", "token_hash", "family_id", "expires_at", "revoked_at",
		}).AddRow(
			int64(99), uint64(7), sql.NullInt64{Int64: 11, Valid: true}, "alice", refreshHash,
			familyID, time.Now().Add(time.Hour), sql.NullTime{},
		))

	// Rotate: mark old + insert replacement in one tx.
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta(markRotatedSQL)).
		WithArgs(int64(99)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(insertRefreshSQL)).
		WithArgs(
			uint64(7),
			sql.NullInt64{Int64: 22, Valid: true},
			sqlmock.AnyArg(),
			familyID,
			"",
			"",
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
		).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(100)))
	mock.ExpectCommit()

	// touchTenantLastUsed
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SET last_used_at = NOW\(\)`).
		WithArgs(uint64(22), uint64(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	ctx := &app.Context{
		Config:  app.ConfigView{RefreshCookieName: "ua_refresh_token", RefreshExpire: 7200},
		Auth:    store.NewAuthRepository(storeDB),
		Tenants: store.NewTenantRepository(storeDB),
		Tokens:  tokens,
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/switch-tenant", strings.NewReader(`{"tenantId":22}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "ua_refresh_token", Value: refreshValue})
	req = req.WithContext(ctxkey.WithUserID(req.Context(), 7))
	rec := httptest.NewRecorder()

	switchTenantHandler(ctx)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"accessToken"`) {
		t.Fatalf("body missing accessToken: %s", rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
