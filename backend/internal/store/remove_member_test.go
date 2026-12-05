package store

import (
	"context"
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

// Deleting a user from one tenant must use the same unbinding path as the
// member page, but keep the sessions of the account's other tenants alive: only
// a globally deleted account revokes every refresh token.
func TestDeleteUserKeepsOtherTenantSessions(t *testing.T) {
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
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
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
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.DeleteUser(ctx, userID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
