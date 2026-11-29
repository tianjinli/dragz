package store

import (
	"context"
	"testing"

	"dragz-admin/backend/internal/pkg/ctxkey"

	"github.com/DATA-DOG/go-sqlmock"
)

const tenantGrantFilter = `r\.tenant_id = \$2 OR ur\.tenant_id = \$2`

func TestPermissionCodesMenusAndRolesUseTenantFromContext(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)

	mock.ExpectQuery(tenantGrantFilter).
		WithArgs(uint64(3), uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"code"}).AddRow("user.create"))

	mock.ExpectQuery(tenantGrantFilter).
		WithArgs(uint64(3), uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"code", "name"}))

	mock.ExpectQuery(tenantGrantFilter).
		WithArgs(uint64(3), uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "parent_id", "type", "name", "code", "route_name", "route_path",
			"component", "redirect", "icon", "sort",
		}))

	repo := NewAuthRepository(&DB{DB: db})
	ctx := ctxkey.WithTenantID(context.Background(), 7)
	codes, err := repo.PermissionCodes(ctx, 3, false)
	if err != nil {
		t.Fatalf("PermissionCodes: %v", err)
	}
	if len(codes) != 1 || codes[0] != "user.create" {
		t.Fatalf("codes = %#v", codes)
	}
	if _, err := repo.UserRoles(ctx, 3); err != nil {
		t.Fatalf("UserRoles: %v", err)
	}
	if _, err := repo.Menus(ctx, 3, false); err != nil {
		t.Fatalf("Menus: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestPermissionCodesUsesZeroTenantWhenContextHasNone(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery(tenantGrantFilter).
		WithArgs(uint64(3), uint64(0)).
		WillReturnRows(sqlmock.NewRows([]string{"code"}))

	repo := NewAuthRepository(&DB{DB: db})
	codes, err := repo.PermissionCodes(context.Background(), 3, false)
	if err != nil {
		t.Fatalf("PermissionCodes: %v", err)
	}
	if len(codes) != 0 {
		t.Fatalf("codes = %#v", codes)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
