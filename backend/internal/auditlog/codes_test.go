package auditlog

import "testing"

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
		{"", "", "", "system", "execute"},
	}
	for _, tc := range cases {
		module, action := NormalizeStored(tc.module, tc.action, tc.permission)
		if string(module) != tc.wantModule || string(action) != tc.wantAction {
			t.Errorf("NormalizeStored(%q, %q, %q) = (%q, %q), want (%q, %q)",
				tc.module, tc.action, tc.permission, module, action, tc.wantModule, tc.wantAction)
		}
	}
}

func TestCatalogLabelsAndKeys(t *testing.T) {
	if len(Modules()) == 0 || len(Actions()) == 0 {
		t.Fatal("catalogue must not be empty")
	}
	for _, entry := range Modules() {
		if !ValidModule(entry.Code) {
			t.Errorf("module %q is not valid", entry.Code)
		}
		if ModuleKey(entry.Code) != "operation.module."+entry.Code {
			t.Errorf("unexpected module key for %q", entry.Code)
		}
		if ModuleLabel(entry.Code, "zh") != entry.ZH || ModuleLabel(entry.Code, "en") != entry.EN {
			t.Errorf("label mismatch for module %q", entry.Code)
		}
	}
	for _, entry := range Actions() {
		if !ValidAction(entry.Code) {
			t.Errorf("action %q is not valid", entry.Code)
		}
		if ActionKey(entry.Code) != "operation.action."+entry.Code {
			t.Errorf("unexpected action key for %q", entry.Code)
		}
		if ActionLabel(entry.Code, "zh") != entry.ZH || ActionLabel(entry.Code, "en") != entry.EN {
			t.Errorf("label mismatch for action %q", entry.Code)
		}
	}
	if ModuleLabel("system.unknown", "zh") != "system.unknown" {
		t.Error("unknown module should fall back to its code")
	}
	if ActionLabel("unknown", "en") != "unknown" {
		t.Error("unknown action should fall back to its code")
	}
}
