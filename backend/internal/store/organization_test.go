package store

import "testing"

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
