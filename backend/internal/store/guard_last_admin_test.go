package store

import (
	"context"
	"errors"
	"testing"

	"dragz-admin/backend/internal/pkg/ctxkey"

	"github.com/DATA-DOG/go-sqlmock"
)

// Disabling from tenant A must still refuse when the account is the sole
// usable administrator of tenant B. The guard flips RLS bypass so the
// stranded scan can see B's membership row.
func TestGuardLastTenantAdminRefusesSoleAdminInOtherTenant(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const callerTenant, otherTenant, userID uint64 = 3, 9, 42
	ctx := ctxkey.WithTenantID(context.Background(), callerTenant)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("3").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	// The account is currently active: only the active -> disabled
	// transition is guarded.
	mock.ExpectQuery(`SELECT enabled FROM sys_user`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"enabled"}).AddRow(true))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT tenant_id FROM sys_tenant_member`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"tenant_id"}).AddRow(otherTenant))
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(otherTenant)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(callerTenant)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member m`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	tx, err := (&DB{DB: db}).BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	err = guardLastTenantAdmin(ctx, tx, callerTenant, userID)
	if !errors.Is(err, ErrLastTenantAdmin) {
		t.Fatalf("err = %v, want ErrLastTenantAdmin", err)
	}
	_ = tx.Rollback()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestGuardLastTenantAdminAllowsWhenPeersRemain(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const callerTenant, userID uint64 = 3, 42
	ctx := ctxkey.WithTenantID(context.Background(), callerTenant)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("3").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	// The account is currently active: only the active -> disabled
	// transition is guarded.
	mock.ExpectQuery(`SELECT enabled FROM sys_user`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"enabled"}).AddRow(true))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT tenant_id FROM sys_tenant_member`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"tenant_id"}).AddRow(callerTenant))
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(callerTenant)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member m`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	tx, err := (&DB{DB: db}).BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	if err := guardLastTenantAdmin(ctx, tx, callerTenant, userID); err != nil {
		t.Fatalf("guardLastTenantAdmin: %v", err)
	}
	_ = tx.Rollback()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// Platform view (tenant 0) uses the same floor: sole admin of any tenant
// cannot be disabled, and advisory lock(0) is never taken.
func TestGuardLastTenantAdminPlatformRefusesSoleAdmin(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const soleTenant, userID uint64 = 9, 42
	ctx := ctxkey.WithTenantID(context.Background(), 0)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	// The account is currently active: only the active -> disabled
	// transition is guarded.
	mock.ExpectQuery(`SELECT enabled FROM sys_user`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"enabled"}).AddRow(true))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT tenant_id FROM sys_tenant_member`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"tenant_id"}).AddRow(soleTenant))
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(soleTenant)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member m`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	tx, err := (&DB{DB: db}).BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	err = guardLastTenantAdmin(ctx, tx, 0, userID)
	if !errors.Is(err, ErrLastTenantAdmin) {
		t.Fatalf("err = %v, want ErrLastTenantAdmin", err)
	}
	_ = tx.Rollback()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestGuardLastTenantAdminPlatformAllowsWhenPeersRemain(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const adminTenant, userID uint64 = 9, 42
	ctx := ctxkey.WithTenantID(context.Background(), 0)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	// The account is currently active: only the active -> disabled
	// transition is guarded.
	mock.ExpectQuery(`SELECT enabled FROM sys_user`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"enabled"}).AddRow(true))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT tenant_id FROM sys_tenant_member`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"tenant_id"}).AddRow(adminTenant))
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).
		WithArgs(int64(adminTenant)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM sys_tenant_member m`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	tx, err := (&DB{DB: db}).BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	if err := guardLastTenantAdmin(ctx, tx, 0, userID); err != nil {
		t.Fatalf("guardLastTenantAdmin: %v", err)
	}
	_ = tx.Rollback()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// An already-disabled account skips the floor entirely: its tenants are
// already stranded and blocking profile edits or a repeated disable would
// only get in the way of repairing the situation.
func TestGuardLastTenantAdminSkipsAlreadyDisabledAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	const callerTenant, userID uint64 = 3, 42
	ctx := ctxkey.WithTenantID(context.Background(), callerTenant)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("3").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT enabled FROM sys_user`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"enabled"}).AddRow(false))
	mock.ExpectRollback()

	tx, err := (&DB{DB: db}).BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	if err := guardLastTenantAdmin(ctx, tx, callerTenant, userID); err != nil {
		t.Fatalf("guardLastTenantAdmin: %v", err)
	}
	_ = tx.Rollback()
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
