package store

import (
	"strings"
	"testing"
)

func TestMenuCodeFromName(t *testing.T) {
	if got := MenuCodeFromName("System User"); got != "system_user" {
		t.Fatalf("ascii words = %q, want system_user", got)
	}
	if got := MenuCodeFromName("新菜单"); got == "" || !strings.HasPrefix(got, "menu_") {
		t.Fatalf("cjk fallback = %q", got)
	}
}

func TestMenuCodeFromRoutePath(t *testing.T) {
	tests := []struct {
		route, name, want, wantPrefix string
	}{
		{route: "/system/config", name: "Config", want: "system_config"},
		{route: "/organization/users", name: "Users", want: "organization_users"},
		{route: "/analytics", name: "Dashboard", want: "analytics"},
		{
			route: "https://example.com/docs",
			name:  "Docs",
			want:  "example_com_docs",
		},
		{route: "relative/path", name: "Fallback Name", want: "fallback_name"},
		{route: "/仅中文", name: "菜单", wantPrefix: "menu_"},
	}
	for _, tc := range tests {
		got := MenuCodeFromRoutePath(tc.route, tc.name)
		if tc.wantPrefix != "" {
			if got == "" || !strings.HasPrefix(got, tc.wantPrefix) {
				t.Fatalf("MenuCodeFromRoutePath(%q, %q) = %q, want prefix %q", tc.route, tc.name, got, tc.wantPrefix)
			}
			continue
		}
		if got != tc.want {
			t.Fatalf("MenuCodeFromRoutePath(%q, %q) = %q, want %q", tc.route, tc.name, got, tc.want)
		}
	}
}
