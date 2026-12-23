package store

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestNotifyInviteUserCallsGuard(t *testing.T) {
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
	mock.ExpectExec(`SELECT public\.dragz_notify_invite_user\(\$1, \$2, \$3, \$4, \$5\)`).
		WithArgs(uint64(3), uint64(7), "title", "body", "42").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.NotifyInviteUser(context.Background(), 3, 7, 42, "title", "body"); err != nil {
		t.Fatalf("NotifyInviteUser: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestNotifyInviteUserIgnoresZeroUser(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	repo := NewTenantRepository(&DB{DB: db})
	if err := repo.NotifyInviteUser(context.Background(), 3, 0, 42, "title", "body"); err != nil {
		t.Fatalf("NotifyInviteUser: %v", err)
	}
}
