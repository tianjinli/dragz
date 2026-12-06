package store

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"dragz-admin/backend/internal/pkg/ctxkey"

	"github.com/DATA-DOG/go-sqlmock"
)

// RemoveMember must drop tenant-scoped grants, release the seat, and revoke
// only that tenant's refresh sessions — never bump the global token_version.
func TestRemoveMemberCleansGrantsAndRevokesTenantSessions(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const tenantID, userID uint64 = 3, 42

	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(tenantID)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT user_id FROM sys_tenant_member`).
		WithArgs(tenantID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(userID))
	mock.ExpectQuery(`SELECT is_tenant_admin FROM sys_tenant_member`).
		WithArgs(tenantID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin"}).AddRow(false))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM sys_user_role WHERE tenant_id = $1 AND user_id = $2`)).
		WithArgs(tenantID, userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM sys_user_position WHERE tenant_id = $1 AND user_id = $2`)).
		WithArgs(tenantID, userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM sys_tenant_member WHERE tenant_id = $1 AND user_id = $2`)).
		WithArgs(tenantID, userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE sys_tenant_quota`).
		WithArgs(tenantID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE sys_tenant_invite`).
		WithArgs(tenantID, userID, uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	for _, table := range []string{"sys_notification", "sys_notice_read"} {
		mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM `+table+` WHERE tenant_id = $1 AND user_id = $2`)).
			WithArgs(tenantID, userID).
			WillReturnResult(sqlmock.NewResult(0, 0))
	}
	mock.ExpectExec(`UPDATE sys_refresh_token`).
		WithArgs(userID, tenantID, "member removed").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.RemoveMember(context.Background(), tenantID, userID); err != nil {
		t.Fatalf("RemoveMember: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// A platform administrator may be unbound even when they are the tenant's only
// administrator, as long as another active platform administrator remains:
// platform administrators can manage the tenant without a membership.
func TestRemoveMemberAllowsPlatformAdminWithOtherPlatformAdmin(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const tenantID, userID uint64 = 3, 42

	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(tenantID)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT user_id FROM sys_tenant_member`).
		WithArgs(tenantID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(userID))
	mock.ExpectQuery(`SELECT is_tenant_admin FROM sys_tenant_member`).
		WithArgs(tenantID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin"}).AddRow(true))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member m`).
		WithArgs(tenantID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM sys_user_role WHERE tenant_id = $1 AND user_id = $2`)).
		WithArgs(tenantID, userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM sys_user_position WHERE tenant_id = $1 AND user_id = $2`)).
		WithArgs(tenantID, userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM sys_tenant_member WHERE tenant_id = $1 AND user_id = $2`)).
		WithArgs(tenantID, userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE sys_tenant_quota`).
		WithArgs(tenantID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE sys_tenant_invite`).
		WithArgs(tenantID, userID, uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	for _, table := range []string{"sys_notification", "sys_notice_read"} {
		mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM `+table+` WHERE tenant_id = $1 AND user_id = $2`)).
			WithArgs(tenantID, userID).
			WillReturnResult(sqlmock.NewResult(0, 0))
	}
	mock.ExpectExec(`UPDATE sys_refresh_token`).
		WithArgs(userID, tenantID, "member removed").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.RemoveMember(context.Background(), tenantID, userID); err != nil {
		t.Fatalf("RemoveMember: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// Without another active platform administrator the last-admin invariant still
// applies, even when the member being unbound is a platform administrator.
func TestRemoveMemberRefusesPlatformAdminWithoutOtherPlatformAdmin(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const tenantID, userID uint64 = 3, 42

	mock.ExpectBegin()
	expectTenantSession(mock)
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(tenantID)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT user_id FROM sys_tenant_member`).
		WithArgs(tenantID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(userID))
	mock.ExpectQuery(`SELECT is_tenant_admin FROM sys_tenant_member`).
		WithArgs(tenantID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"is_tenant_admin"}).AddRow(true))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member m`).
		WithArgs(tenantID, userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT EXISTS`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectRollback()

	repo := NewTenantRepository(&DB{DB: db})
	err = repo.RemoveMember(context.Background(), tenantID, userID)
	if !errors.Is(err, ErrLastTenantAdmin) {
		t.Fatalf("RemoveMember error = %v, want ErrLastTenantAdmin", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// Deleting a user is a platform operation and must never unbind a tenant on the
// caller's behalf. A global account that still has any membership row (disabled
// included) is refused: the operator has to remove those memberships first.
func TestDeleteUserRefusesWhenMembershipsRemain(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const tenantID, userID uint64 = 3, 42
	ctx := ctxkey.WithTenantID(context.Background(), tenantID)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("3").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id, is_super_admin, deleted_at FROM sys_user`).
		WithArgs(int64(userID)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "is_super_admin", "deleted_at"}).
			AddRow(int64(userID), false, nil))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectRollback()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.DeleteUser(ctx, userID)
	if !errors.Is(err, ErrUserHasMemberships) {
		t.Fatalf("DeleteUser error = %v, want ErrUserHasMemberships", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// A zero-membership account is soft deleted together with every refresh token.
// The membership count runs on the platform identity with RLS bypass so it sees
// every tenant, not just the caller's.
func TestDeleteUserSoftDeletesUnclaimedAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const tenantID, userID uint64 = 3, 42
	ctx := ctxkey.WithTenantID(context.Background(), tenantID)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("3").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT id, is_super_admin, deleted_at FROM sys_user`).
		WithArgs(int64(userID)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "is_super_admin", "deleted_at"}).
			AddRow(int64(userID), false, nil))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(regexp.QuoteMeta(`UPDATE sys_user SET deleted_at = NOW(), status = 0, updated_by = $2`)).
		WithArgs(int64(userID), uint64(0)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE sys_refresh_token`).
		WithArgs("user deleted", userID).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.DeleteUser(ctx, userID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
