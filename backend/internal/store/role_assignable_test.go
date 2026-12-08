package store

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAssertRolesAssignableGrandfathersCurrentRoles(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Role 5 is already assigned but disabled; role 6 is a new, in-scope one.
	mock.ExpectQuery("SELECT status FROM sys_role").
		WithArgs(int64(6)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(1)))
	mock.ExpectQuery("SELECT data_scope FROM sys_role").
		WithArgs(int64(6)).
		WillReturnRows(sqlmock.NewRows([]string{"data_scope"}).AddRow(int16(DataScopeDept)))

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.AssertRolesAssignable(
		context.Background(),
		DataScope{All: false, DepartmentIDs: []uint64{2}},
		[]uint64{5, 6},
		[]uint64{5},
	)
	if err != nil {
		t.Fatalf("AssertRolesAssignable with preserved role = %v, want nil", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAssertRolesAssignableStillRefusesNewDisabledRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	mock.ExpectQuery("SELECT status FROM sys_role").
		WithArgs(int64(6)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(0)))

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.AssertRolesAssignable(context.Background(), DataScope{All: true}, []uint64{5, 6}, []uint64{5})
	if !errors.Is(err, ErrRoleDisabled) {
		t.Fatalf("err = %v, want ErrRoleDisabled", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAssertDepartmentsEnabledDiffGrandfathersCurrent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	// Department 5 is preserved (disabled); only the new id 6 is checked.
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status FROM sys_department WHERE id = $1 AND deleted_at IS NULL`)).
		WithArgs(int64(6)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(1)))
	mock.ExpectRollback()

	repo := NewAuthRepository(&DB{DB: db})
	tx, err := repo.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := assertDepartmentsEnabledDiff(context.Background(), tx, []uint64{5, 6}, []uint64{5}); err != nil {
		t.Fatalf("assertDepartmentsEnabledDiff = %v, want nil", err)
	}
}

func TestAssertDepartmentsEnabledDiffRefusesNewDisabled(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT status FROM sys_department WHERE id = $1 AND deleted_at IS NULL`)).
		WithArgs(int64(6)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(0)))
	mock.ExpectRollback()

	repo := NewAuthRepository(&DB{DB: db})
	tx, err := repo.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	err = assertDepartmentsEnabledDiff(context.Background(), tx, []uint64{5, 6}, []uint64{5})
	if !errors.Is(err, ErrDepartmentDisabled) {
		t.Fatalf("err = %v, want ErrDepartmentDisabled", err)
	}
}
