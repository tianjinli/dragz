package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"dragz-admin/backend/internal/store/sqlc"

	"github.com/DATA-DOG/go-sqlmock"
)

// The menu-status path is deliberately narrow: status is a display flag, so a
// sync-owned button is toggled with one UPDATE and no managed lookup. A
// regression that re-introduces the lookup shows up as an unexpected query.
func TestUpdateMenuStatusTogglesAnyLiveRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectExec("UPDATE sys_menu SET status").
		WithArgs(int16(0), int64(5), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.UpdateMenuStatus(context.Background(), 5, 0); err != nil {
		t.Fatalf("UpdateMenuStatus: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateMenuStatusMissingRowIsNotFound(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectExec("UPDATE sys_menu SET status").
		WithArgs(int16(1), int64(5), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 0))

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateMenuStatus(context.Background(), 5, 1)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("UpdateMenuStatus on a missing row = %v, want ErrNotFound", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// The edit drawer still may not change a sync-owned button's status: the list
// switch is that row's only entry point, so the server keeps its own copy.
func TestLockManagedMenuFieldsKeepsStatusForSyncedButton(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery("SELECT type FROM sys_menu").
		WithArgs(int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{"type"}).AddRow("button"))
	mock.ExpectQuery("SELECT parent_id, type, code, method, path, plugin_id, status, managed").
		WithArgs(int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{
			"parent_id", "type", "code", "method", "path", "plugin_id", "status", "managed",
		}).AddRow(int64(2), "button", "system:user:create", "POST", "/api/system/users", "", int16(1), int16(1)))

	repo := NewAuthRepository(&DB{DB: db})
	got, err := repo.lockManagedMenuFields(context.Background(), 5, SaveMenuInput{
		Name: "改名", Sort: 9, Status: 0,
	})
	if err != nil {
		t.Fatalf("lockManagedMenuFields: %v", err)
	}
	if got.Status != 0 {
		t.Fatalf("status = %d, want the submitted 0 (the drawer switch stays editable)", got.Status)
	}
	if got.Name != "改名" || got.Sort != 9 {
		t.Fatalf("name/sort = %q/%d, want 改名/9", got.Name, got.Sort)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestResolveMenuScopeInheritsFromParent(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectBegin()
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	mock.ExpectQuery("WITH RECURSIVE chain").
		WithArgs(int64(12)).
		WillReturnRows(sqlmock.NewRows([]string{"scope"}).AddRow("tenant"))
	mock.ExpectRollback()

	got, err := resolveMenuScope(context.Background(), &Tx{Tx: tx}, SaveMenuInput{
		ParentID: 12, Type: "page", Scope: "inherit",
	})
	if err != nil {
		t.Fatalf("resolveMenuScope: %v", err)
	}
	if got != "tenant" {
		t.Fatalf("scope = %q, want tenant", got)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestResolveMenuScopeDirectoryAlwaysInherits(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectBegin()
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	mock.ExpectQuery("WITH RECURSIVE chain").
		WithArgs(int64(0)).
		WillReturnRows(sqlmock.NewRows([]string{"scope"}).AddRow("platform"))
	mock.ExpectRollback()

	got, err := resolveMenuScope(context.Background(), &Tx{Tx: tx}, SaveMenuInput{
		Type: "directory", Scope: "tenant",
	})
	if err != nil {
		t.Fatalf("resolveMenuScope: %v", err)
	}
	if got != "platform" {
		t.Fatalf("root directory scope = %q, want platform", got)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// Only deletion is refused for a sync-owned row; status is no longer part of
// that guard.
func TestDeleteMenuStillRefusesSyncOwnedButton(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery("SELECT parent_id, type, code, method, path, plugin_id, status, managed").
		WithArgs(int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{
			"parent_id", "type", "code", "method", "path", "plugin_id", "status", "managed",
		}).AddRow(int64(2), "button", "system:user:create", "POST", "/api/system/users", "", int16(1), int16(1)))

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.DeleteMenu(context.Background(), 5); !errors.Is(err, ErrMenuButtonManaged) {
		t.Fatalf("DeleteMenu on a sync-owned button = %v, want ErrMenuButtonManaged", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestDropNonPageComponent(t *testing.T) {
	cases := []struct {
		name      string
		menuType  string
		component string
		want      string
	}{
		{name: "page keeps its component", menuType: "page", component: "/system/user/index", want: "/system/user/index"},
		{name: "directory drops it", menuType: "directory", component: "/system/user/index", want: ""},
		{name: "button drops it", menuType: "button", component: "/system/user/index", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := dropNonPageComponent(SaveMenuInput{Type: tc.menuType, Component: tc.component})
			if got.Component != tc.want {
				t.Fatalf("component = %q, want %q", got.Component, tc.want)
			}
		})
	}
}

// grantMenuRow builds one ListMenuResourcesRow for the grant tests: only id and
// parent_id drive resolveGrantMenuIDs, the rest just satisfies the scan.
func grantMenuRow(id int64, parent uint64) sqlcstore.ListMenuResourcesRow {
	return sqlcstore.ListMenuResourcesRow{
		ID: id, ParentID: parent, Type: "page", Name: "row", Code: "code",
		Managed: 0, Sort: 0, Status: 1, CreatedAt: time.Time{},
	}
}

// Granting a button without its parent page yields a working permission code
// but an invisible page (the sidebar aggregates parents from granted non-button
// rows). resolveGrantMenuIDs is the boundary that closes that gap.
func TestResolveGrantMenuIDsCompletesAncestors(t *testing.T) {
	menus := []sqlcstore.ListMenuResourcesRow{
		grantMenuRow(10, 0), grantMenuRow(11, 10), grantMenuRow(20, 0), grantMenuRow(21, 20), grantMenuRow(50, 0),
	}
	got := resolveGrantMenuIDs(menus, []uint64{11, 21, 500})
	want := []uint64{10, 11, 20, 21} // ancestors 10 and 20 filled in; 500 dropped
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resolveGrantMenuIDs = %v, want %v", got, want)
	}
}

func TestResolveGrantMenuIDsDirtyData(t *testing.T) {
	cases := []struct {
		name      string
		menus     []sqlcstore.ListMenuResourcesRow
		requested []uint64
		want      []uint64
	}{
		{
			// parent_id points at a deleted row: keep what was collected.
			name:      "dangling parent keeps the child",
			menus:     []sqlcstore.ListMenuResourcesRow{grantMenuRow(30, 99)},
			requested: []uint64{30},
			want:      []uint64{30},
		},
		{
			// Two rows claiming each other as parent: the walk must stop, not spin.
			name:      "parent cycle is cut",
			menus:     []sqlcstore.ListMenuResourcesRow{grantMenuRow(21, 22), grantMenuRow(22, 21)},
			requested: []uint64{22},
			want:      []uint64{21, 22},
		},
		{
			name:      "self parent is a one-stop walk",
			menus:     []sqlcstore.ListMenuResourcesRow{grantMenuRow(40, 40)},
			requested: []uint64{40},
			want:      []uint64{40},
		},
		{
			name:      "duplicates collapse",
			menus:     []sqlcstore.ListMenuResourcesRow{grantMenuRow(10, 0), grantMenuRow(11, 10)},
			requested: []uint64{11, 11, 10},
			want:      []uint64{10, 11},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveGrantMenuIDs(tc.menus, tc.requested)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("resolveGrantMenuIDs = %v, want %v", got, tc.want)
			}
		})
	}
}

// Full pass through SaveRoleGrants: the submitted ids are replaced by the
// ancestor-completed set, still ascending, inside the replace-all transaction.
func TestSaveRoleGrantsInsertsCompletedMenuSet(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery("SELECT is_system FROM sys_role").
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"is_system"}).AddRow(false))
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE sys_role SET data_scope").
		WithArgs(int16(1), int64(7), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM sys_role_menu").
		WithArgs(int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	menuRows := sqlmock.NewRows([]string{
		"id", "parent_id", "type", "name", "code", "route_name", "route_path",
		"component", "redirect", "icon", "method", "path", "managed", "sort", "status", "created_at", "scope",
	}).
		AddRow(int64(10), int64(0), "directory", "组织权限", "organization", "Organization", "/organization", "", "", "", "", "", int16(0), int32(10), int16(1), time.Time{}, "tenant").
		AddRow(int64(11), int64(10), "page", "用户管理", "system_user", "SystemUser", "/organization/users", "/system/user/index", "", "", "", "", int16(0), int32(11), int16(1), time.Time{}, "tenant").
		AddRow(int64(20), int64(0), "directory", "系统管理", "settings", "Settings", "/settings", "", "", "", "", "", int16(0), int32(20), int16(1), time.Time{}, "tenant").
		AddRow(int64(21), int64(20), "page", "字典管理", "system_dict", "SystemDict", "/settings/dictionaries", "/system/dict/index", "", "", "", "", int16(0), int32(21), int16(1), time.Time{}, "tenant").
		AddRow(int64(50), int64(0), "directory", "运维审计", "operations", "Operations", "/operations", "", "", "", "", "", int16(0), int32(50), int16(1), time.Time{}, "tenant")
	mock.ExpectQuery("SELECT id, parent_id, type, name").
		WillReturnRows(menuRows)
	// 11 pulls in 10, 21 pulls in 20; 500 (unknown) and 50 (unrequested) stay out.
	for _, menuID := range []int64{10, 11, 20, 21} {
		mock.ExpectExec("INSERT INTO sys_role_menu").
			WithArgs(int64(7), menuID).
			WillReturnResult(sqlmock.NewResult(0, 1))
	}
	mock.ExpectExec("DELETE FROM sys_role_department").
		WithArgs(int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.SaveRoleGrants(context.Background(), RoleGrants{
		RoleID: 7, DataScope: 1, MenuIDs: []uint64{11, 21, 500, 21},
	})
	if err != nil {
		t.Fatalf("SaveRoleGrants: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
