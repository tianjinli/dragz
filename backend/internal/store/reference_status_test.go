package store

import (
	"context"
	"errors"
	"testing"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestDepartmentAncestorsForUpdateKeepsUnchangedDisabledParent(t *testing.T) {
	repo := &AuthRepository{}
	got, err := repo.departmentAncestorsForUpdate(
		context.Background(), 2, "0,1,2", 2,
	)
	if err != nil {
		t.Fatalf("departmentAncestorsForUpdate: %v", err)
	}
	if got != "0,1,2" {
		t.Fatalf("ancestors = %q, want %q", got, "0,1,2")
	}
}

func TestAssertMenuParentAssignable(t *testing.T) {
	tests := []struct {
		name       string
		assignable bool
		wantErr    bool
	}{
		{name: "live parent", assignable: true},
		{name: "disabled parent", assignable: false, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("sqlmock: %v", err)
			}
			defer func() { _ = db.Close() }()
			mock.ExpectQuery("SELECT m.status = 1 AND").
				WithArgs(int64(7)).
				WillReturnRows(sqlmock.NewRows([]string{"assignable"}).AddRow(tt.assignable))

			repo := NewAuthRepository(&DB{DB: db})
			err = repo.assertMenuParentAssignable(context.Background(), 7)
			if tt.wantErr && !errors.Is(err, ErrMenuParentInvalid) {
				t.Fatalf("assertMenuParentAssignable = %v, want ErrMenuParentInvalid", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("assertMenuParentAssignable: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("sql expectations: %v", err)
			}
		})
	}
}

func TestValidateDepartmentLeaderRefusesNewDisabledLeader(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(uint64(11), uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"is_member"}).AddRow(true))
	mock.ExpectQuery("SELECT status FROM sys_user").
		WithArgs(uint64(11)).
		WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow(int16(0)))

	ctx := ctxkey.WithTenantID(context.Background(), 3)
	leaderID := uint64(11)
	repo := NewAuthRepository(&DB{DB: db})
	err = repo.validateDepartmentLeader(ctx, sqlcstore.New(db), &leaderID, false)
	if !errors.Is(err, ErrDepartmentLeaderInvalid) {
		t.Fatalf("validateDepartmentLeader = %v, want ErrDepartmentLeaderInvalid", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestAssertInviteRefsEnabledRejectsStaleRole(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectBegin()
	sqlTx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	tx := &Tx{Tx: sqlTx}
	defer func() { _ = tx.Rollback() }()

	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(int64(11), uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	invite := Invite{TenantID: 3, RoleIDs: []int64{11}}
	err = assertInviteRefsEnabled(context.Background(), tx, invite)
	if !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("assertInviteRefsEnabled = %v, want ErrInviteInvalid", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestValidateDepartmentLeaderGrandfathersUnchangedDisabledLeader(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(uint64(11), uint64(3)).
		WillReturnRows(sqlmock.NewRows([]string{"is_member"}).AddRow(true))

	ctx := ctxkey.WithTenantID(context.Background(), 3)
	leaderID := uint64(11)
	repo := NewAuthRepository(&DB{DB: db})
	err = repo.validateDepartmentLeader(ctx, sqlcstore.New(db), &leaderID, true)
	if err != nil {
		t.Fatalf("validateDepartmentLeader with preserved leader: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
