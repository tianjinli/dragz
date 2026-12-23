package kernel_test

import (
	"net/http"
	"strings"
	"testing"

	"dragz-admin/backend/internal/auditlog"
	"dragz-admin/backend/internal/kernel"
	"dragz-admin/backend/internal/plugin"
)

type stubPlugin struct {
	meta   plugin.Meta
	routes []plugin.Route
}

func (s stubPlugin) Meta() plugin.Meta      { return s.meta }
func (s stubPlugin) Routes() []plugin.Route { return s.routes }

// A permission code becomes exactly one sys_menu button row, so two plugins
// must never claim the same code: the startup sync would hand one plugin's
// grants to the other without any error.
func TestBuildRejectsPermissionCodeOwnedByTwoPlugins(t *testing.T) {
	_, err := kernel.Build([]plugin.Plugin{
		stubPlugin{
			meta:   plugin.Meta{ID: "alpha", Builtin: true},
			routes: []plugin.Route{{Method: http.MethodGet, Path: "/api/alpha", Permission: "alpha:query"}},
		},
		stubPlugin{
			meta:   plugin.Meta{ID: "beta"},
			routes: []plugin.Route{{Method: http.MethodGet, Path: "/api/beta", AnyOf: []string{"beta:query", "alpha:query"}}},
		},
	})
	if err == nil {
		t.Fatal("expected an error for a permission code declared by two plugins")
	}
	if !strings.Contains(err.Error(), "alpha:query") {
		t.Fatalf("error should name the offending code, got %v", err)
	}
}

// One plugin may reuse a code across several routes (list + detail), which is
// the common case for :query.
func TestBuildAllowsRepeatedCodeWithinOnePlugin(t *testing.T) {
	_, err := kernel.Build([]plugin.Plugin{
		stubPlugin{
			meta: plugin.Meta{ID: "alpha", Builtin: true},
			routes: []plugin.Route{
				{Method: http.MethodGet, Path: "/api/alpha", Permission: "alpha:query"},
				{Method: http.MethodGet, Path: "/api/alpha/:id", Permission: "alpha:query"},
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Every audited mutation must resolve to a catalogue module; there is no
// generic "system" fallback to absorb routes that forgot to declare one.
func TestBuildRejectsAuditedRouteWithoutModule(t *testing.T) {
	_, err := kernel.Build([]plugin.Plugin{stubPlugin{
		meta:   plugin.Meta{ID: "alpha", Builtin: true},
		routes: []plugin.Route{{Method: http.MethodPost, Path: "/api/alpha/custom"}},
	}})
	if err == nil || !strings.Contains(err.Error(), "no valid operation-log module") {
		t.Fatalf("expected a missing-module error, got %v", err)
	}
}

func TestBuildRejectsAuditedRouteWithUnknownAction(t *testing.T) {
	_, err := kernel.Build([]plugin.Plugin{stubPlugin{
		meta: plugin.Meta{ID: "alpha", Builtin: true},
		routes: []plugin.Route{{
			Method: http.MethodPost, Path: "/api/alpha/custom",
			Permission: "system:user:create", AuditAction: "bogus",
		}},
	}})
	if err == nil || !strings.Contains(err.Error(), "no valid operation-log action") {
		t.Fatalf("expected an unknown-action error, got %v", err)
	}
}

// Routes that never reach the audit middleware do not need a module code.
func TestBuildAllowsUnauditedRoutesWithoutModule(t *testing.T) {
	disabled := false
	_, err := kernel.Build([]plugin.Plugin{stubPlugin{
		meta: plugin.Meta{ID: "alpha", Builtin: true},
		routes: []plugin.Route{
			{Method: http.MethodGet, Path: "/api/alpha"},
			{Method: http.MethodPost, Path: "/api/alpha/public", Public: true},
			{Method: http.MethodPost, Path: "/api/alpha/skip", Audit: &disabled},
		},
	}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// A plugin that declares its own operation-log codes can classify its routes
// without modifying the core catalogue; Build installs those codes for the
// running process so auditRoute and the filter options see the same list.
func TestBuildAcceptsDeclaredPluginAuditCatalog(t *testing.T) {
	defer func() { _ = auditlog.SetContributions(nil) }()
	_, err := kernel.Build([]plugin.Plugin{stubPlugin{
		meta: plugin.Meta{
			ID:           "demo",
			AuditModules: []plugin.AuditEntry{{Code: "demo.invoice", ZH: "发票管理", EN: "Invoices"}},
			AuditActions: []plugin.AuditEntry{{Code: "reconcile", ZH: "对账", EN: "Reconcile"}},
		},
		routes: []plugin.Route{{
			Method: http.MethodPost, Path: "/api/demo/invoices/reconcile",
			Permission: "demo:invoice:reconcile",
		}},
	}})
	if err != nil {
		t.Fatalf("Build with declared audit codes: %v", err)
	}
	if !auditlog.ValidModule("demo.invoice") || !auditlog.ValidAction("reconcile") {
		t.Fatal("declared codes were not installed into the active audit catalogue")
	}
	if got := auditlog.ModuleLabel("demo.invoice", "zh"); got != "发票管理" {
		t.Fatalf("module label = %q", got)
	}
}

func TestBuildRejectsDuplicatePluginAuditCode(t *testing.T) {
	decl := []plugin.AuditEntry{{Code: "demo.invoice", ZH: "发票", EN: "Invoices"}}
	_, err := kernel.Build([]plugin.Plugin{
		stubPlugin{meta: plugin.Meta{ID: "alpha", AuditModules: decl}},
		stubPlugin{meta: plugin.Meta{ID: "beta", AuditModules: decl}},
	})
	if err == nil || !strings.Contains(err.Error(), "already declared") {
		t.Fatalf("expected duplicate audit code error, got %v", err)
	}
}
