package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
)

const findRefreshSessionSQL = `SELECT rt.id, rt.user_id, rt.tenant_id, u.username, rt.token_hash, rt.family_id,
  rt.expires_at, rt.revoked_at
FROM sys_refresh_token rt
INNER JOIN sys_user u ON u.id = rt.user_id
WHERE rt.token_hash = $1 AND u.deleted_at IS NULL
LIMIT 1`

const markRefreshTokenRotatedSQL = `UPDATE sys_refresh_token SET revoked_at = NOW(),
  revoke_reason = 'rotated', last_used_at = NOW()
WHERE id = $1 AND revoked_at IS NULL`

const insertRefreshTokenSQL = `INSERT INTO sys_refresh_token
  (user_id, tenant_id, token_hash, family_id, device_id, device_name, ip, user_agent, expires_at,
   created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $1)
RETURNING id`

func forcedPasswordUserRows() *sqlmock.Rows {
	return sqlmock.NewRows([]string{
		"id", "username", "password_hash", "nickname", "email", "mobile",
		"enabled", "is_super_admin", "must_change_password", "password_usable", "failed_login_count", "locked_until", "token_version", "avatar_file_id",
		"gender", "birthday", "bio", "created_at", "updated_at", "last_login_at", "password_changed_at",
	}).AddRow(42, "admin", "hash", "Admin", "", "", true, 1, 1, true, 0, nil, 0, nil, 0, nil, "", time.Now(), time.Now(), nil, nil)
}

func expectForcedPasswordLookup(mock sqlmock.Sqlmock) {
	mock.ExpectQuery("SELECT id, username").
		WithArgs(int64(42)).
		WillReturnRows(forcedPasswordUserRows())
}

// Public routes skip Authenticate and Guard, so /api/auth/refresh can mint a
// fresh access token for an account that still owes a password change. The
// restriction is enforced when that token is next used on a protected route.
func TestForcedPasswordChangeBlocksRefreshedTokenOnProtectedRoute(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)

	tokens := security.NewTokenManager("test-secret", "dragz", 3600, 7200)
	ctx := &app.Context{
		Tokens: tokens,
		Config: app.ConfigView{RefreshCookieName: "ua_refresh_token"},
		Auth:   store.NewAuthRepository(&store.DB{DB: db}),
	}

	refreshToken := "session-refresh-token"
	refreshHash := security.HashOpaqueToken(refreshToken)
	mock.ExpectQuery(regexp.QuoteMeta(findRefreshSessionSQL)).
		WithArgs(refreshHash).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "tenant_id", "username", "token_hash", "family_id", "expires_at", "revoked_at",
		}).AddRow(7, 42, nil, "admin", refreshHash, "family-1", time.Now().Add(time.Hour), nil))
	expectForcedPasswordLookup(mock)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta(markRefreshTokenRotatedSQL)).
		WithArgs(int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(insertRefreshTokenSQL)).
		WithArgs(uint64(42), nil, sqlmock.AnyArg(), "family-1", "", "", "192.0.2.1", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(8)))
	mock.ExpectCommit()

	refreshReq := httptest.NewRequest(http.MethodPost, "/api/auth/refresh",
		strings.NewReader(`{"refreshToken":"`+refreshToken+`"}`))
	refreshReq.Header.Set("Content-Type", "application/json")
	refreshRec := httptest.NewRecorder()
	refreshHandler(ctx)(refreshRec, refreshReq)
	if refreshRec.Code != http.StatusOK {
		t.Fatalf("refresh status = %d, want 200; body = %s", refreshRec.Code, refreshRec.Body.String())
	}
	var refreshed struct {
		Code int `json:"code"`
		Data struct {
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(refreshRec.Body.Bytes(), &refreshed); err != nil {
		t.Fatalf("decode refresh response: %v", err)
	}
	if refreshed.Code != 0 || refreshed.Data.AccessToken == "" {
		t.Fatalf("refresh response = %s, want an access token", refreshRec.Body.String())
	}

	// The refreshed token is indistinguishable from a freshly issued session
	// token: the flag lives in the user row, not in the JWT.
	expectForcedPasswordLookup(mock)
	blocked := authenticate(ctx, guard(ctx, plugin.Route{
		Method: http.MethodGet, Path: "/api/system/users", Permission: "system:user:query",
	}, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/system/users", nil)
	req.Header.Set("Authorization", "Bearer "+refreshed.Data.AccessToken)
	rec := httptest.NewRecorder()
	blocked(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Code != errors.CodePasswordChangeRequired {
		t.Fatalf("code = %d, want %d", body.Code, errors.CodePasswordChangeRequired)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// OAuth exchange returns a token minted by the callback with the same
// Tokens.Issue call. It is a public route too, so assert the restriction by
// walking the real authenticate → guard chain with such a token.
func TestForcedPasswordChangeBlocksOAuthIssuedToken(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.MatchExpectationsInOrder(false)

	tokens := security.NewTokenManager("test-secret", "dragz", 3600, 7200)
	pair, err := tokens.Issue(42, "admin", 0, 0, 0)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	expectForcedPasswordLookup(mock)

	ctx := &app.Context{Tokens: tokens, Auth: store.NewAuthRepository(&store.DB{DB: db})}
	handler := authenticate(ctx, guard(ctx, plugin.Route{
		Method: http.MethodGet, Path: "/api/system/users", Permission: "system:user:query",
	}, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/system/users", nil)
	req.Header.Set("Authorization", "Bearer "+pair.AccessToken)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body = %s", rec.Code, rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
