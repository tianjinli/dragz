package store

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestEnsureWorkbenchMenuInjectsWhenMissing(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(`code = 'dashboard'`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "parent_id", "type", "name", "code", "route_name", "route_path",
			"component", "redirect", "icon", "sort",
		}).AddRow(1, 0, "page", "工作台", "dashboard", "Analytics", "/analytics",
			"/dashboard/analytics/index", "", "lucide:layout-dashboard", 0))

	repo := NewAuthRepository(&DB{DB: db})
	menus, err := ensureWorkbenchMenu(context.Background(), repo, nil)
	if err != nil {
		t.Fatalf("ensureWorkbenchMenu: %v", err)
	}
	if len(menus) != 1 || menus[0].Code != "dashboard" {
		t.Fatalf("menus = %+v", menus)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestEnsureWorkbenchMenuKeepsExisting(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	repo := NewAuthRepository(&DB{DB: db})
	existing := []Menu{{ID: 1, Code: "dashboard", RoutePath: "/analytics", Name: "工作台"}}
	menus, err := ensureWorkbenchMenu(context.Background(), repo, existing)
	if err != nil {
		t.Fatalf("ensureWorkbenchMenu: %v", err)
	}
	if len(menus) != 1 || menus[0].Name != "工作台" {
		t.Fatalf("menus = %+v", menus)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
