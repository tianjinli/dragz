package auditlog

import (
	"testing"
	"unicode/utf8"
)

func TestModuleFromPermission(t *testing.T) {
	cases := map[string]string{
		"system:user:create":          "system.user",
		"system:config:update":        "system.config",
		"system:config:auth-provider": "system.config",
		"system:dict:item:create":     "system.dict",
		"system:tenantConfig:update":  "system.tenantconfig",
		"platform:tenant:manage":      "platform.tenant",
		"platform:plan:update":        "platform.plan",
		"":                            "",
	}
	for permission, want := range cases {
		if got := string(ModuleFromPermission(permission)); got != want {
			t.Errorf("ModuleFromPermission(%q) = %q, want %q", permission, got, want)
		}
	}
}

func TestActionFromPermission(t *testing.T) {
	cases := map[string]string{
		"system:user:create":          "create",
		"system:user:reset-password":  "reset_password",
		"system:user:force-logout":    "force_logout",
		"system:role:grant":           "grant",
		"system:member:invite":        "invite",
		"system:file:upload":          "upload",
		"system:job:manage":           "",
		"system:session:manage":       "",
		"system:config:auth-provider": "",
		"":                            "",
	}
	for permission, want := range cases {
		if got := string(ActionFromPermission(permission)); got != want {
			t.Errorf("ActionFromPermission(%q) = %q, want %q", permission, got, want)
		}
	}
}

func TestModuleFromRoute(t *testing.T) {
	cases := []struct {
		name, permission, explicit, path, want string
	}{
		{"explicit wins", "system:user:create", "auth.profile", "/api/system/users", "auth.profile"},
		{"permission wins", "system:config:update", "", "/api/system/configs/foo", "system.config"},
		{"auth path hint", "", "", "/api/auth/custom", "auth.session"},
		{"tenant path hint", "", "", "/api/tenant/custom", "system.member"},
		{"platform has no generic fallback", "", "", "/api/platform/custom", ""},
		{"unknown path has no generic fallback", "", "", "/api/other/custom", ""},
	}
	for _, tc := range cases {
		if got := string(ModuleFromRoute(tc.permission, tc.explicit, tc.path)); got != tc.want {
			t.Errorf("%s: ModuleFromRoute(%q, %q, %q) = %q, want %q",
				tc.name, tc.permission, tc.explicit, tc.path, got, tc.want)
		}
	}
}

func TestActionFromRoute(t *testing.T) {
	cases := []struct {
		name       string
		permission string
		explicit   string
		method     string
		want       Action
	}{
		{"explicit wins", "system:user:create", "batch_delete", "POST", ActionBatchDelete},
		{"permission wins over method", "system:user:reset-password", "", "POST", ActionResetPassword},
		{"generic manage falls back to method", "system:job:manage", "", "POST", ActionCreate},
		{"put falls back to update", "system:job:manage", "", "PUT", ActionUpdate},
		{"delete falls back to delete", "system:job:manage", "", "DELETE", ActionDelete},
		{"non-crud falls back to execute", "", "", "GET", ActionExecute},
	}
	for _, tc := range cases {
		if got := ActionFromRoute(tc.permission, tc.explicit, tc.method); got != tc.want {
			t.Errorf("%s: ActionFromRoute(%q, %q, %q) = %q, want %q",
				tc.name, tc.permission, tc.explicit, tc.method, got, tc.want)
		}
	}
}

func TestNormalizeStored(t *testing.T) {
	cases := []struct {
		module, action, permission string
		wantModule, wantAction     string
	}{
		{"system", "create_or_execute", "system:user:create", "system.user", "create"},
		{"tenant", "create_or_execute", "system:member:invite", "system.member", "invite"},
		{"auth", "create_or_execute", "", "auth", "execute"},
		{"system.user", "create", "system:user:create", "system.user", "create"},
		{"system.user", "unbind", "system:user:social-unbind", "system.user", "unbind_oauth"},
		{"", "", "", "", "execute"},
	}
	for _, tc := range cases {
		module, action := NormalizeStored(tc.module, tc.action, tc.permission)
		if string(module) != tc.wantModule || string(action) != tc.wantAction {
			t.Errorf("NormalizeStored(%q, %q, %q) = (%q, %q), want (%q, %q)",
				tc.module, tc.action, tc.permission, module, action, tc.wantModule, tc.wantAction)
		}
	}
}

func TestResolveStored(t *testing.T) {
	cases := []struct {
		name                       string
		module, action, permission string
		wantModule                 Module
		wantAction                 Action
		wantOK                     bool
	}{
		{"legacy system with permission", "system", "create_or_execute", "system:user:create", ModuleUser, ActionCreate, true},
		{"legacy empty with permission", "", "batch-delete", "system:role:batch-delete", ModuleRole, ActionBatchDelete, true},
		{"hyphenated module in catalogue", "system.mail-template", "create", "system:mail-template:create", ModuleMailTemplate, ActionCreate, true},
		{"path-segment module re-derived from permission", "members", "delete", "system:member:delete", ModuleMember, ActionDelete, true},
		{"legacy without permission is unresolved", "system", "create_or_execute", "", "system", ActionExecute, false},
		{"out-of-catalogue module is unresolved", "system.mail-templatex", "create", "", Module("system.mail-templatex"), ActionCreate, false},
		{"out-of-catalogue action is unresolved", "system.user", "mystery", "system:user:manage", ModuleUser, Action("mystery"), false},
		{"retired unbind action maps to unbind_oauth", "system.user", "unbind", "system:user:social-unbind", ModuleUser, ActionUnbindOAuth, true},
		{"already canonical is unchanged", "system.user", "update", "system:user:update", ModuleUser, ActionUpdate, true},
	}
	for _, tc := range cases {
		module, action, ok := ResolveStored(tc.module, tc.action, tc.permission)
		if module != tc.wantModule || action != tc.wantAction || ok != tc.wantOK {
			t.Errorf("%s: ResolveStored(%q, %q, %q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.name, tc.module, tc.action, tc.permission, module, action, ok,
				tc.wantModule, tc.wantAction, tc.wantOK)
		}
	}
}

func TestCatalogLabels(t *testing.T) {
	if len(Modules()) == 0 || len(Actions()) == 0 {
		t.Fatal("catalogue must not be empty")
	}
	for _, entry := range Modules() {
		if !ValidModule(entry.Code) {
			t.Errorf("module %q is not valid", entry.Code)
		}
		if ModuleLabel(entry.Code, "zh") != entry.ZH || ModuleLabel(entry.Code, "en") != entry.EN {
			t.Errorf("label mismatch for module %q", entry.Code)
		}
	}
	for _, entry := range Actions() {
		if !ValidAction(entry.Code) {
			t.Errorf("action %q is not valid", entry.Code)
		}
		if ActionLabel(entry.Code, "zh") != entry.ZH || ActionLabel(entry.Code, "en") != entry.EN {
			t.Errorf("label mismatch for action %q", entry.Code)
		}
		// Prefer concise 4-character labels, but allow up to 6 when a shorter
		// phrase would lose the operation's meaning (e.g. 解绑社交账号).
		if n := utf8.RuneCountInString(entry.ZH); n < 2 || n > 6 {
			t.Errorf("action %q label %q has %d characters, want 2..6", entry.Code, entry.ZH, n)
		}
	}
	if ModuleLabel("system.unknown", "zh") != "system.unknown" {
		t.Error("unknown module should fall back to its code")
	}
	if ModuleLabel("system", "zh") != "system" || ValidModule("system") {
		t.Error("the generic system module must not be in the catalogue")
	}
	if ActionLabel("unknown", "en") != "unknown" {
		t.Error("unknown action should fall back to its code")
	}
	modules, moduleCodes := Modules(), ModuleCodes()
	if len(moduleCodes) != len(modules) {
		t.Fatalf("ModuleCodes() = %d, want %d", len(moduleCodes), len(modules))
	}
	for i, entry := range modules {
		if moduleCodes[i] != entry.Code {
			t.Errorf("ModuleCodes()[%d] = %q, want %q", i, moduleCodes[i], entry.Code)
		}
	}
	catalogue := Actions()
	codes := ActionCodes()
	if len(codes) != len(catalogue) {
		t.Fatalf("ActionCodes() = %d, want %d", len(codes), len(catalogue))
	}
	for i, entry := range catalogue {
		if codes[i] != entry.Code {
			t.Errorf("ActionCodes()[%d] = %q, want %q", i, codes[i], entry.Code)
		}
	}
}
