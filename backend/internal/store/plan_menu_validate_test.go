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
	live, err := validatePlanMenus(context.Background(), tx, []uint64{7, 9}, []uint64{7})
	if err != nil {
		t.Fatalf("validatePlanMenus = %v, want nil", err)
	}
	if len(live) != 2 || live[0] != 7 || live[1] != 9 {
		t.Fatalf("live = %v, want [7 9]", live)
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
	_, err = validatePlanMenus(context.Background(), tx, []uint64{9}, nil)
	if !errors.Is(err, ErrPlanMenuInvalid) {
		t.Fatalf("err = %v, want ErrPlanMenuInvalid", err)
	}
}

// A plan that still binds a menu retired by a later sync must remain editable:
// the preserved tombstone is dropped from the binding instead of failing the
// whole save with ErrPlanMenuInvalid.
func TestValidatePlanMenusDropsRetiredPreservedMenu(t *testing.T) {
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
	// 7 is the retired preserved row; only 9 still exists.
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT id FROM sys_menu
WHERE id = ANY($1::bigint[]) AND deleted_at IS NULL`)).
		WithArgs(pq.Array([]uint64{7, 9})).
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
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(9)))
	mock.ExpectRollback()

	repo := NewAuthRepository(&DB{DB: db})
	tx, err := repo.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	live, err := validatePlanMenus(context.Background(), tx, []uint64{7, 9}, []uint64{7})
	if err != nil {
		t.Fatalf("validatePlanMenus = %v, want nil", err)
	}
	if len(live) != 1 || live[0] != 9 {
		t.Fatalf("live = %v, want [9]", live)
	}
}

// An id that is neither live nor already bound is still an operator error.
func TestValidatePlanMenusRefusesUnknownNewMenu(t *testing.T) {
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
		WithArgs(pq.Array([]uint64{8})).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectRollback()

	repo := NewAuthRepository(&DB{DB: db})
	tx, err := repo.db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	_, err = validatePlanMenus(context.Background(), tx, []uint64{8}, nil)
	if !errors.Is(err, ErrPlanMenuInvalid) {
		t.Fatalf("err = %v, want ErrPlanMenuInvalid", err)
	}
}
