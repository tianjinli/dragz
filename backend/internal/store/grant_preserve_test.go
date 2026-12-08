package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// A disabled menu (or one owned by a disabled plugin) is no longer pickable,
// but an existing grant must survive an unrelated role save. Soft-deleted
// menus must not be resurrected.
func TestStaleRoleMenuIDsKeepsLiveUnpickableGrants(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()

	mock.ExpectQuery("SELECT menu_id FROM sys_role_menu").
		WithArgs(uint64(9)).
		WillReturnRows(sqlmock.NewRows([]string{"menu_id"}).AddRow(uint64(1)).AddRow(uint64(2)).AddRow(uint64(3)))
	columns := []string{
		"id", "parent_id", "type", "name", "code", "route_path", "component", "redirect",
		"icon", "method", "path", "managed", "sort", "status", "created_at", "visible",
	}
	mock.ExpectQuery("SELECT id, parent_id, type, name, code").WillReturnRows(
		sqlmock.NewRows(columns).
			AddRow(int64(1), uint64(0), "page", "A", "a", "", "", "", "", "", "", int16(0), int32(1), int16(1), time.Now(), true).
			AddRow(int64(2), uint64(0), "page", "B", "b", "", "", "", "", "", "", int16(0), int32(2), int16(0), time.Now(), true),
	)

	assignable := []sqlcstore.ListAssignableMenuResourcesRow{{ID: 1}}
	got, err := staleRoleMenuIDs(context.Background(), sqlcstore.New(db), 9, assignable)
	if err != nil {
		t.Fatalf("staleRoleMenuIDs: %v", err)
	}
	if !reflect.DeepEqual(got, []uint64{2}) {
		t.Fatalf("stale ids = %v, want [2]", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
