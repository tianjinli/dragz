package store

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestFirstForUserOrdersByLastUsed(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`ORDER BY m\.last_used_at DESC NULLS LAST`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name"}).
			AddRow(int64(22), "beta", "Beta"))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	got, err := repo.FirstForUser(context.Background(), 7)
	if err != nil {
		t.Fatalf("FirstForUser: %v", err)
	}
	if got.ID != 22 || got.Code != "beta" {
		t.Fatalf("got = %+v, want id=22 code=beta", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestTouchLastUsedUpdatesMembership(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SET last_used_at = NOW\(\)`).
		WithArgs(uint64(22), uint64(7)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.TouchLastUsed(context.Background(), 7, 22); err != nil {
		t.Fatalf("TouchLastUsed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestTouchLastUsedSkipsZeroIDs(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.TouchLastUsed(context.Background(), 0, 22); err != nil {
		t.Fatalf("zero user: %v", err)
	}
	if err := repo.TouchLastUsed(context.Background(), 7, 0); err != nil {
		t.Fatalf("zero tenant: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
