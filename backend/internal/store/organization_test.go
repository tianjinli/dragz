package store

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

func TestFormatDepartmentAncestorPath(t *testing.T) {
	names := map[uint64]string{
		1: "总部",
		2: "研发中心",
		3: "销售中心",
	}

	tests := []struct {
		ancestors string
		want      string
	}{
		{ancestors: "0", want: ""},
		{ancestors: "0,1", want: "总部"},
		{ancestors: "0,1,2", want: "总部 / 研发中心"},
		{ancestors: "0,1,3", want: "总部 / 销售中心"},
	}

	for _, tt := range tests {
		if got := formatDepartmentAncestorPath(tt.ancestors, names); got != tt.want {
			t.Fatalf("formatDepartmentAncestorPath(%q) = %q, want %q", tt.ancestors, got, tt.want)
		}
	}
}

func TestRestrictDepartmentTreeKeepsScopeAndAncestors(t *testing.T) {
	// 1 总部
	// ├ 2 研发中心
	// │ ├ 4 平台组
	// │ └ 5 前端组
	// └ 3 销售中心
	items := []Department{
		{ID: 1, ParentID: 0, Ancestors: "0", Name: "总部"},
		{ID: 2, ParentID: 1, Ancestors: "0,1", Name: "研发中心"},
		{ID: 3, ParentID: 1, Ancestors: "0,1", Name: "销售中心"},
		{ID: 4, ParentID: 2, Ancestors: "0,1,2", Name: "平台组"},
		{ID: 5, ParentID: 2, Ancestors: "0,1,2", Name: "前端组"},
	}

	got := restrictDepartmentTree(items, DataScope{DepartmentIDs: []uint64{4}})
	ids := make([]uint64, 0, len(got))
	for _, item := range got {
		ids = append(ids, item.ID)
	}
	// The covered department plus its ancestors, so the tree still renders.
	want := []uint64{1, 2, 4}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}

	// A scope naming nothing the caller can see yields no rows at all.
	if got := restrictDepartmentTree(items, DataScope{DepartmentIDs: []uint64{99}}); len(got) != 0 {
		t.Fatalf("unknown department leaked %v", got)
	}
}

// TestUpdateDepartmentOnRequestTransaction locks down the RLS-sensitive edit
// path. sys_department is FORCE RLS: the old-leader lookup must run on the
// request transaction (which carries app.tenant_id), never on a bare pooled
// connection that fails closed and reports "department not found" on every
// rename. sqlmock does not emulate RLS, so this test asserts the query sequence
// runs inside the transaction's savepoint — the real fail-closed behaviour is
// covered by the end-to-end API check.
func TestUpdateDepartmentOnRequestTransaction(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	repo := NewAuthRepository(&DB{DB: db})
	base := ctxkey.WithTenantID(context.Background(), 1)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("1").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
	outer, err := repo.db.BeginTx(base, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	ctx := ctxkey.WithTx(base, outer.Tx)

	// Parent info and the old-leader lookup both run on the request transaction.
	mock.ExpectQuery(`SELECT parent_id, ancestors FROM sys_department`).
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"parent_id", "ancestors"}).AddRow(1, "0,1"))
	mock.ExpectQuery(`SELECT leader_user_id FROM sys_department`).
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"leader_user_id"}).AddRow(sql.NullInt64{}))
	// UpdateDepartment opens a nested savepoint on the same transaction.
	mock.ExpectExec(`SAVEPOINT sp_\d+`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE sys_department SET parent_id`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`RELEASE SAVEPOINT sp_\d+`).WillReturnResult(sqlmock.NewResult(0, 0))

	input := SaveDepartmentInput{
		ParentID: 1, Code: "rd", Name: "研发中心", Enabled: true, Sort: 1,
	}
	if err := repo.UpdateDepartment(ctx, 7, input); err != nil {
		t.Fatalf("rename on request transaction should succeed: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
	_ = outer.Rollback()
}
