package store

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
)

func TestValidatePlanMenusGrandfathersPreservedDisabledMenu(t *testing.T) {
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
	// Existence check covers both the preserved disabled menu and the new one.
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM sys_menu
WHERE id = ANY($1::bigint[]) AND deleted_at IS NULL`)).
		WithArgs(pq.Array([]uint64{7, 9})).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(7)).AddRow(uint64(9)))
	mock.ExpectQuery(`WITH RECURSIVE platform_tree`).
		WithArgs(pq.Array([]uint64{7, 9})).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	// Only the newly added id 9 must be assignable; 7 is preserved.
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT m.id FROM sys_menu m
LEFT JOIN sys_plugin p ON p.plugin_id = m.plugin_id
WHERE m.id = ANY($1::bigint[]) AND m.deleted_at IS NULL
  AND m.enabled = TRUE
  AND (m.plugin_id = '' OR COALESCE(p.enabled, FALSE))`)).
		WithArgs(pq.Array([]uint64{9})).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(9)))
	mock.ExpectRollback()

	repo := NewAuthRepository(&DB{DB: db})
	tx, err := repo.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := validatePlanMenus(context.Background(), tx, []uint64{7, 9}, []uint64{7}); err != nil {
		t.Fatalf("validatePlanMenus = %v, want nil", err)
	}
}

func TestValidatePlanMenusRefusesNewDisabledMenu(t *testing.T) {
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
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM sys_menu
WHERE id = ANY($1::bigint[]) AND deleted_at IS NULL`)).
		WithArgs(pq.Array([]uint64{9})).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(9)))
	mock.ExpectQuery(`WITH RECURSIVE platform_tree`).
		WithArgs(pq.Array([]uint64{9})).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT m.id FROM sys_menu m
LEFT JOIN sys_plugin p ON p.plugin_id = m.plugin_id
WHERE m.id = ANY($1::bigint[]) AND m.deleted_at IS NULL
  AND m.enabled = TRUE
  AND (m.plugin_id = '' OR COALESCE(p.enabled, FALSE))`)).
		WithArgs(pq.Array([]uint64{9})).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectRollback()

	repo := NewAuthRepository(&DB{DB: db})
	tx, err := repo.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	err = validatePlanMenus(context.Background(), tx, []uint64{9}, nil)
	if !errors.Is(err, ErrPlanMenuInvalid) {
		t.Fatalf("err = %v, want ErrPlanMenuInvalid", err)
	}
}
