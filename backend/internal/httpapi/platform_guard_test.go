package httpapi

import "testing"

// TestPlatformConsoleIsGuarded pins the rule that the platform console is a
// route-level capability, not a consequence of "no tenant role holds this
// code". Every one of these paths writes a table without a tenant_id.
func TestPlatformConsoleIsGuarded(t *testing.T) {
	guarded := []string{
		"/api/system/menus",
		"/api/system/menus/:id",
		"/api/system/configs",
		"/api/system/configs/:key",
		"/api/system/auth-providers",
		"/api/system/storage-configs",
		"/api/system/storage-configs/:id/test",
		"/api/system/mail-configs",
		"/api/system/mail-configs/:id",
		"/api/system/mail-configs/:id/enabled",
		"/api/system/mail-configs/:id/default",
		"/api/system/sms-configs",
		"/api/system/sms-configs/:id",
		"/api/system/sms-configs/:id/enabled",
		"/api/system/sms-configs/:id/default",
		"/api/system/dictionaries",
		"/api/system/dictionary-items/:id",
		"/api/system/jobs",
		"/api/system/jobs/:id/run",
		"/api/system/plugins",
		"/api/system/plugins/:id/enabled",
		"/api/system/plugins/:id",
		"/api/system/plugins/:id/install",
	}
	// The menu list is read by the tenant role editor to render its grant tree;
	// the handler bounds a non-superadmin caller by the plan. Only the writes
	// stay platform-only.
	tenantReadable := map[string]bool{"/api/system/menus": true}

	found := make(map[string]bool, len(guarded))
	for _, route := range Routes() {
		for _, path := range guarded {
			if route.Path != path {
				continue
			}
			found[path] = true
			if route.Method != "GET" || !tenantReadable[path] {
				if !route.Platform {
					t.Errorf("%s %s is not Platform-gated", route.Method, path)
				}
			}
		}
	}
	for _, path := range guarded {
		if !found[path] {
			t.Errorf("route %s is gone; update the platform-console list", path)
		}
	}
}

// TestTenantReadableSurfacesStayOpen guards the three reads a tenant page
// actually calls. Adding Platform to them would break the tenant UI silently.
func TestTenantReadableSurfacesStayOpen(t *testing.T) {
	open := map[string]bool{
		"/api/system/configs/public":          false,
		"/api/system/dictionary-values/:code": false,
		"/api/system/mail-logs":               false,
		"/api/system/roles/:id/grants":        false,
		"/api/system/upload-limit":            false,
		"/api/system/mail-status":             false,
	}
	for _, route := range Routes() {
		if _, ok := open[route.Path]; !ok {
			continue
		}
		open[route.Path] = true
		if route.Platform {
			t.Errorf("%s %s must stay tenant-reachable", route.Method, route.Path)
		}
	}
	for path, seen := range open {
		if !seen {
			t.Errorf("route %s is gone; update the tenant-readable list", path)
		}
	}
}
