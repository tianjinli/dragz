package auditlog_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"dragz-admin/backend/internal/auditlog"
)

// TestCheckCatalogueMatchesCode guards against drift between the Go catalogue
// and the sys_audit_catalog seed rows in the consolidated core baseline
// (001_system_init.sql), which backs the function-backed CHECK constraints.
func TestCheckCatalogueMatchesCode(t *testing.T) {
	codes := func(entries []auditlog.Entry) []string {
		out := make([]string, 0, len(entries))
		for _, entry := range entries {
			out = append(out, entry.Code)
		}
		return out
	}
	moduleList, actionList := codes(auditlog.Modules()), codes(auditlog.Actions())
	path001 := filepath.Join("..", "..", "migrations", "001_system_init.sql")
	body001, err := os.ReadFile(path001)
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "INSERT INTO public.sys_audit_catalog VALUES ("
	seedModules, seedActions := []string{}, []string{}
	for _, line := range strings.Split(string(body001), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(line, prefix), ",")
		kind := strings.Trim(parts[0], "' ")
		code := strings.Trim(parts[1], "' ")
		if kind == "module" {
			seedModules = append(seedModules, code)
		} else {
			seedActions = append(seedActions, code)
		}
	}
	if strings.Join(seedModules, "|") != strings.Join(moduleList, "|") ||
		strings.Join(seedActions, "|") != strings.Join(actionList, "|") {
		t.Fatalf("%s: catalogue seed drifted from internal/auditlog:\nmodules: %v\nwant:    %v\nactions: %v\nwant:    %v",
			path001, seedModules, moduleList, seedActions, actionList)
	}
}

func TestContributionsExtendActiveCatalog(t *testing.T) {
	defer func() {
		if err := auditlog.SetContributions(nil); err != nil {
			t.Fatalf("restore core catalog: %v", err)
		}
	}()

	contribs := map[string]auditlog.Contribution{
		"demo": {
			Modules: []auditlog.Entry{{Code: "demo.invoice", ZH: "发票管理", EN: "Invoices"}},
			Actions: []auditlog.Entry{{Code: "reconcile", ZH: "对账", EN: "Reconcile"}},
		},
	}
	if err := auditlog.SetContributions(contribs); err != nil {
		t.Fatalf("SetContributions: %v", err)
	}

	if !auditlog.ValidModule("demo.invoice") || !auditlog.ValidAction("reconcile") {
		t.Fatal("plugin contribution must be valid in the active catalogue")
	}
	if got := auditlog.ModuleLabel("demo.invoice", "zh"); got != "发票管理" {
		t.Fatalf("zh module label = %q", got)
	}
	if got := auditlog.ActionLabel("reconcile", "en"); got != "Reconcile" {
		t.Fatalf("en action label = %q", got)
	}
	if got := auditlog.ActionFromPermission("demo:invoice:reconcile"); got != "reconcile" {
		t.Fatalf("ActionFromPermission = %q, want reconcile", got)
	}
	m, a, ok := auditlog.ResolveStored("demo.invoice", "reconcile", "demo:invoice:reconcile")
	if !ok || string(m) != "demo.invoice" || string(a) != "reconcile" {
		t.Fatalf("ResolveStored = (%q, %q, %v)", m, a, ok)
	}
}

func TestBuildCatalogRejectsConflictsAndKeepsActiveUnchanged(t *testing.T) {
	coreCount := len(auditlog.Modules())
	if _, err := auditlog.BuildCatalog(map[string]auditlog.Contribution{
		"demo": {Modules: []auditlog.Entry{{Code: "system.user", ZH: "冲突", EN: "Conflict"}}},
	}); err == nil {
		t.Fatal("expected conflict with a core module code")
	}
	if _, err := auditlog.BuildCatalog(map[string]auditlog.Contribution{
		"demo": {Actions: []auditlog.Entry{{Code: "Bad-Code", ZH: "坏", EN: "Bad"}}},
	}); err == nil {
		t.Fatal("expected invalid code error")
	}
	if _, err := auditlog.BuildCatalog(map[string]auditlog.Contribution{
		"demo": {Modules: []auditlog.Entry{{Code: "demo.a", ZH: "", EN: "Missing ZH"}}},
	}); err == nil {
		t.Fatal("expected missing label error")
	}
	if got := len(auditlog.Modules()); got != coreCount {
		t.Fatalf("failed builds changed the active catalogue: %d -> %d", coreCount, got)
	}
}

func TestActiveCatalogIsSafeForConcurrentReads(t *testing.T) {
	defer func() { _ = auditlog.SetContributions(nil) }()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if n%2 == 0 {
					_ = auditlog.SetContributions(map[string]auditlog.Contribution{
						"demo": {Modules: []auditlog.Entry{{Code: "demo.invoice", ZH: "发票", EN: "Invoices"}}},
					})
				} else {
					_ = auditlog.ModuleCodes()
					_ = auditlog.ValidModule("system.user")
				}
			}
		}(i)
	}
	wg.Wait()
}
