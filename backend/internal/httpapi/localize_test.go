package httpapi

import (
	"context"
	"net/http/httptest"
	"testing"

	"dragz-admin/backend/internal/store"
)

func TestLocalizeOperationLogRowsLeavesUnmappedContentEmpty(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/system/logs/operation", nil)
	loader := &fakeOperationLabelLoader{
		routes: []store.RouteLabel{{
			Code: "system:user:create", Name: "新增用户",
			Method: "POST", Path: "/api/system/users",
		}},
	}
	items := []store.OperationLog{
		{Method: "POST", Path: "/api/unmapped"},
		{Permission: "system:missing:perm", Method: "POST", Path: "/api/system/users"},
	}

	got := localizeOperationLogRows(request, loader, items)
	if len(got) != 2 || got[0].OperationContent != "" || got[1].OperationContent != "" {
		t.Fatalf("operation content = %+v, want empty when permission is blank or unknown", got)
	}
	if got[0].Method != "POST" || got[0].Path != "/api/unmapped" {
		t.Fatalf("raw method/path were lost: %+v", got[0])
	}
}

func TestLocalizeOperationLogRowsIgnoresPathWhenPermissionMissing(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/system/logs/operation", nil)
	loader := &fakeOperationLabelLoader{
		routes: []store.RouteLabel{{
			Code: "system:user:create", Name: "新增用户",
			Method: "POST", Path: "/api/system/users",
		}},
	}
	// Same method/path as a known button, but no permission on the audit row.
	items := []store.OperationLog{{Method: "POST", Path: "/api/system/users"}}

	got := localizeOperationLogRows(request, loader, items)
	if len(got) != 1 || got[0].OperationContent != "" {
		t.Fatalf("operation content = %+v, want empty without permission (no path match)", got)
	}
}

type fakeOperationLabelLoader struct {
	routes []store.RouteLabel
}

func (f *fakeOperationLabelLoader) RouteLabels(context.Context) ([]store.RouteLabel, error) {
	return f.routes, nil
}

func TestLocalizeOperationLogRowsShowsSourcePermissionText(t *testing.T) {
	request := httptest.NewRequest("GET", "/api/system/logs/operation", nil)
	loader := &fakeOperationLabelLoader{
		routes: []store.RouteLabel{{
			Code: "system:notice:manage", Name: "发布通知公告",
			Method: "POST", Path: "/api/system/notices",
		}},
	}
	items := []store.OperationLog{{
		Permission: "system:notice:manage", Method: "POST", Path: "/api/system/notices",
	}}

	got := localizeOperationLogRows(request, loader, items)
	if len(got) != 1 || got[0].OperationContent != "发布通知公告" {
		t.Fatalf("operation content = %+v, want the source-language button text", got)
	}
	if got[0].Method != "POST" || got[0].Path != "/api/system/notices" {
		t.Fatalf("raw method/path were lost: %+v", got[0])
	}
}
