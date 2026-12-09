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
	mock.ExpectExec("UPDATE sys_menu SET enabled").
		WithArgs(false, int64(5), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.UpdateMenuStatus(context.Background(), 5, false); err != nil {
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
	mock.ExpectExec("UPDATE sys_menu SET enabled").
		WithArgs(true, int64(5), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 0))

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateMenuStatus(context.Background(), 5, true)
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

func TestUpdateMenuVisibleTogglesAnyLiveRow(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectExec("UPDATE sys_menu SET visible").
		WithArgs(false, int64(5), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))

	repo := NewAuthRepository(&DB{DB: db})
	if err := repo.UpdateMenuVisible(context.Background(), 5, false); err != nil {
		t.Fatalf("UpdateMenuVisible: %v", err)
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
	mock.ExpectQuery("SELECT parent_id, type, code, method, path, plugin_id, enabled, managed").
		WithArgs(int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{
			"parent_id", "type", "code", "method", "path", "plugin_id", "enabled", "managed",
		}).AddRow(int64(2), "button", "system:user:create", "POST", "/api/system/users", "", true, true))

	repo := NewAuthRepository(&DB{DB: db})
	got, err := repo.lockManagedMenuFields(context.Background(), 5, SaveMenuInput{
		Name: "改名", Sort: 9, Enabled: false,
	})
	if err != nil {
		t.Fatalf("lockManagedMenuFields: %v", err)
	}
	if got.Enabled {
		t.Fatalf("enabled = %v, want false (the drawer switch stays editable)", got.Enabled)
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

// Only deletion is refused for a sync-owned row; status is no longer part of
// that guard.
func TestDeleteMenuStillRefusesSyncOwnedButton(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery("SELECT parent_id, type, code, method, path, plugin_id, enabled, managed").
		WithArgs(int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{
			"parent_id", "type", "code", "method", "path", "plugin_id", "enabled", "managed",
		}).AddRow(int64(2), "button", "system:user:create", "POST", "/api/system/users", "", true, true))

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

func TestPinDirectoryPageMenuCodeKeepsStoredCode(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery("SELECT parent_id, type, code, method, path, plugin_id, enabled, managed").
		WithArgs(int64(4)).
		WillReturnRows(sqlmock.NewRows([]string{
			"parent_id", "type", "code", "method", "path", "plugin_id", "enabled", "managed",
		}).AddRow(int64(0), "page", "dashboard", "", "", "", true, false))

	repo := NewAuthRepository(&DB{DB: db})
	got, err := repo.PinDirectoryPageMenuCode(context.Background(), 4, SaveMenuInput{
		Type: "page", Code: "analytics", Name: "工作台", RoutePath: "/analytics",
	})
	if err != nil {
		t.Fatalf("PinDirectoryPageMenuCode: %v", err)
	}
	if got.Code != "dashboard" {
		t.Fatalf("code = %q, want dashboard", got.Code)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestPinDirectoryPageMenuCodeLeavesButtonUnchanged(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery("SELECT parent_id, type, code, method, path, plugin_id, enabled, managed").
		WithArgs(int64(5)).
		WillReturnRows(sqlmock.NewRows([]string{
			"parent_id", "type", "code", "method", "path", "plugin_id", "enabled", "managed",
		}).AddRow(int64(2), "button", "system:user:export", "GET", "/api/system/users/export", "", true, false))

	repo := NewAuthRepository(&DB{DB: db})
	want := SaveMenuInput{
		Type: "button", Code: "system:user:rename", Name: "导出", Sort: 2,
	}
	got, err := repo.PinDirectoryPageMenuCode(context.Background(), 5, want)
	if err != nil {
		t.Fatalf("PinDirectoryPageMenuCode: %v", err)
	}
	if got.Code != want.Code {
		t.Fatalf("code = %q, want %q", got.Code, want.Code)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestUpdateMenuKeepsDirectoryPageCode(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)
	mock.ExpectQuery("SELECT parent_id FROM sys_menu").
		WithArgs(int64(4)).
		WillReturnRows(sqlmock.NewRows([]string{"parent_id"}).AddRow(int64(0)))
	mock.ExpectQuery("SELECT type FROM sys_menu").
		WithArgs(int64(4)).
		WillReturnRows(sqlmock.NewRows([]string{"type"}).AddRow("page"))
	mock.ExpectQuery("SELECT parent_id, type, code, method, path, plugin_id, enabled, managed").
		WithArgs(int64(4)).
		WillReturnRows(sqlmock.NewRows([]string{
			"parent_id", "type", "code", "method", "path", "plugin_id", "enabled", "managed",
		}).AddRow(int64(0), "page", "dashboard", "", "", "", true, false))
	mock.ExpectQuery("SELECT menu_parent_is_descendant").
		WithArgs(uint64(4), uint64(0)).
		WillReturnRows(sqlmock.NewRows([]string{"menu_parent_is_descendant"}).AddRow(false))
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("false").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("UPDATE sys_menu SET parent_id").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "dashboard",
			"/analytics/renamed", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), int64(4), sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.UpdateMenu(context.Background(), 4, SaveMenuInput{
		ParentID: 0, Type: "page", Name: "工作台",
		Code: "analytics_renamed", RoutePath: "/analytics/renamed",
		Component: "/dashboard/analytics/index", Sort: 0, Enabled: true,
	})
	if err != nil {
		t.Fatalf("UpdateMenu: %v", err)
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
		Managed: false, Sort: 0, Enabled: true, CreatedAt: time.Time{},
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
	// No pre-existing grants: the compatibility read finds nothing to keep.
	menuColumns := []string{
		"id", "parent_id", "type", "name", "code", "route_path",
		"component", "redirect", "icon", "method", "path", "managed", "sort", "enabled", "created_at", "visible",
	}
	mock.ExpectQuery("SELECT menu_id FROM sys_role_menu").
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"menu_id"}))
	mock.ExpectQuery("SELECT id, parent_id, type, name, code").
		WillReturnRows(sqlmock.NewRows(menuColumns))
	mock.ExpectExec("DELETE FROM sys_role_menu").
		WithArgs(int64(7)).
		WillReturnResult(sqlmock.NewResult(0, 0))
	// Column list mirrors ListAssignableMenuResources (17 columns, no scope:
	// plan scope is resolved by app_menu_effective_scope elsewhere).
	menuRows := sqlmock.NewRows([]string{
		"id", "parent_id", "type", "name", "code", "route_path",
		"component", "redirect", "icon", "method", "path", "managed", "sort", "enabled", "created_at", "visible",
	}).
		AddRow(int64(10), int64(0), "directory", "组织权限", "organization", "/organization", "", "", "", "", "", false, int32(10), true, time.Time{}, true).
		AddRow(int64(11), int64(10), "page", "用户管理", "system_user", "/organization/users", "/system/user/index", "", "", "", "", false, int32(11), true, time.Time{}, true).
		AddRow(int64(20), int64(0), "directory", "系统管理", "settings", "/settings", "", "", "", "", "", false, int32(20), true, time.Time{}, true).
		AddRow(int64(21), int64(20), "page", "字典管理", "system_dict", "/settings/dictionaries", "/system/dict/index", "", "", "", "", false, int32(21), true, time.Time{}, true).
		AddRow(int64(50), int64(0), "directory", "运维审计", "operations", "/operations", "", "", "", "", "", false, int32(50), true, time.Time{}, true)
	mock.ExpectQuery("SELECT m.id, m.parent_id, m.type, m.name").
		WillReturnRows(menuRows)
	// 11 pulls in 10, 21 pulls in 20; 500 (unknown) and 50 (unrequested) stay out.
	for _, menuID := range []int64{10, 11, 20, 21} {
		mock.ExpectExec("INSERT INTO sys_role_menu").
			WithArgs(int64(7), menuID).
			WillReturnResult(sqlmock.NewResult(0, 1))
	}
	// replaceRoleDepartments reads current departments before the replace-all
	// so a disabled id the role already holds can be grandfathered.
	mock.ExpectQuery("SELECT department_id FROM sys_role_department").
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"department_id"}))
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
