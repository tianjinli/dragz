package store

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

const changeSelfPasswordSQL = `UPDATE sys_user
SET password_hash = $1, must_change_password = 0, password_changed_at = NOW(),
  failed_login_count = 0, locked_until = NULL, token_version = token_version + 1, updated_at = NOW()
WHERE id = $2 AND password_hash = $3 AND deleted_at IS NULL`

const revokeUserRefreshTokensSQL = `UPDATE sys_refresh_token SET revoked_at = COALESCE(revoked_at, NOW()),
  revoke_reason = CASE WHEN revoked_at IS NULL THEN $1 ELSE revoke_reason END
WHERE user_id = $2 AND revoked_at IS NULL`

const createBootstrapAdminSQL = `-- name: CreateBootstrapAdmin :one
INSERT INTO sys_user
  (username, password_hash, display_name, status, is_super_admin, must_change_password)
VALUES ($1, $2, 'Administrator', 1, 1, 0)
RETURNING id
`

const upsertBootstrapTenantMemberSQL = `-- name: UpsertTenantMember :exec
INSERT INTO sys_tenant_member (tenant_id, user_id, department_id, is_tenant_admin, is_platform_operator, status,
  created_by, updated_by)
VALUES ($1, $2, $3, $4,
  $5, $6, $7, $7)
ON CONFLICT (tenant_id, user_id) DO UPDATE
SET department_id = EXCLUDED.department_id,
    is_tenant_admin = EXCLUDED.is_tenant_admin,
    is_platform_operator = EXCLUDED.is_platform_operator,
    status = EXCLUDED.status,
    updated_at = NOW(),
    -- created_by keeps the first writer: an upsert is an edit, not a creation.
    updated_by = EXCLUDED.updated_by
`

func TestCreateBootstrapAdminLeavesDepartmentUnset(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(createBootstrapAdminSQL)).
		WithArgs("admin", "password-hash").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO sys_user_role (user_id, role_id, created_by) VALUES ($1, $2, $3)`)).
		WithArgs(uint64(1), uint64(1), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(upsertBootstrapTenantMemberSQL)).
		WithArgs(uint64(1), uint64(1), sql.NullInt64{}, true, true, int16(1), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.CreateBootstrapAdmin("admin", "password-hash"); err != nil {
		t.Fatalf("CreateBootstrapAdmin: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// The old hash must be part of the predicate: two tabs submitting the same
// initial password must not both be able to replace it.
func TestChangeSelfPasswordUsesOldHashAsCompareAndSwap(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)

	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(regexp.QuoteMeta(changeSelfPasswordSQL)).
		WithArgs("new-hash", int64(42), "old-hash").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(revokeUserRefreshTokensSQL)).
		WithArgs("password changed", uint64(42)).
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.ChangeSelfPassword(context.Background(), 42, "old-hash", "new-hash"); err != nil {
		t.Fatalf("ChangeSelfPassword: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// A lost race returns a conflict instead of silently succeeding on a row the
// caller no longer owns, and it must not revoke the winner's sessions.
func TestChangeSelfPasswordReportsLostRace(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)

	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(regexp.QuoteMeta(changeSelfPasswordSQL)).
		WithArgs("new-hash", int64(42), "stale-hash").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.ChangeSelfPassword(context.Background(), 42, "stale-hash", "new-hash")
	if !errors.Is(err, ErrPasswordConflict) {
		t.Fatalf("error = %v, want ErrPasswordConflict", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
