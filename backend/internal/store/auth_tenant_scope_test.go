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

	// Every non-super-admin read resolves the tenant's plan bound first: the
	// open subscription, then the plan's menu set.
	expectBound := func() {
		mock.ExpectQuery(`FROM sys_tenant_subscription`).
			WithArgs(uint64(7)).
			WillReturnRows(sqlmock.NewRows([]string{"plan_id"}).AddRow(5))
		mock.ExpectQuery(`WITH RECURSIVE`).
			WithArgs(uint64(5), sqlmock.AnyArg()).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(100))
	}
	expectBound()
	mock.ExpectQuery(`SELECT code FROM sys_menu`).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"code"}).AddRow("user.create"))

	mock.ExpectQuery(tenantGrantFilter).
		WithArgs(uint64(3), uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"code"}).AddRow("user.create"))

	mock.ExpectQuery(tenantGrantFilter).
		WithArgs(uint64(3), uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"code", "name"}))

	expectBound()
	mock.ExpectQuery(tenantGrantFilter).
		WithArgs(uint64(3), uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "parent_id", "type", "name", "code", "route_name", "route_path",
			"component", "redirect", "icon", "sort",
		}))
	// Role grants omitted the workbench; Menus always injects it for home access.
	mock.ExpectQuery(`code = 'dashboard'`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "parent_id", "type", "name", "code", "route_name", "route_path",
			"component", "redirect", "icon", "sort",
		}).AddRow(1, 0, "page", "工作台", "dashboard", "Analytics", "/analytics",
			"/dashboard/analytics/index", "", "lucide:layout-dashboard", 0))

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
	menus, err := repo.Menus(ctx, 3, false)
	if err != nil {
		t.Fatalf("Menus: %v", err)
	}
	if len(menus) != 1 || menus[0].Code != "dashboard" || menus[0].RoutePath != "/analytics" {
		t.Fatalf("menus = %+v, want workbench injected", menus)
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
