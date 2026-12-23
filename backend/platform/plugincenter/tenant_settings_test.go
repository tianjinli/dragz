package plugincenter

import (
	"context"
	"strings"
	"testing"

	"dragz-admin/backend/internal/plugin"
)

func settingFixture() plugin.TenantSetting {
	min, max := 0.0, 60.0
	return plugin.TenantSetting{
		Key:          "demo.maxInvoices",
		Group:        "demo",
		GroupZH:      "演示插件",
		GroupEN:      "Demo",
		NameZH:       "发票上限",
		NameEN:       "Invoice limit",
		RemarkZH:     "每月上限",
		RemarkEN:     "Monthly limit",
		ValueType:    "number",
		DefaultValue: "10",
		Required:     true,
		Min:          &min,
		Max:          &max,
	}
}

func TestValidateTenantSettings(t *testing.T) {
	if err := validateTenantSettings([]plugin.Meta{
		{ID: "system", Name: "系统管理", Builtin: true},
		{ID: "demo", Name: "示例插件", TenantSettings: []plugin.TenantSetting{settingFixture()}},
	}); err != nil {
		t.Fatalf("valid declaration: %v", err)
	}

	bad := []struct {
		name   string
		mutate func(*plugin.TenantSetting)
		want   string
	}{
		{"wrong prefix", func(s *plugin.TenantSetting) { s.Key = "other.maxInvoices" }, "invalid tenant setting key"},
		{"bad group", func(s *plugin.TenantSetting) { s.Group = "Bad-Group" }, "invalid tenant setting group"},
		{"missing group translation", func(s *plugin.TenantSetting) { s.GroupEN = "" }, "GroupZH and GroupEN"},
		{"missing name", func(s *plugin.TenantSetting) { s.NameEN = "" }, "NameZH and NameEN"},
		{"bad value type", func(s *plugin.TenantSetting) { s.ValueType = "float" }, "unsupported value type"},
		{"bounds on string", func(s *plugin.TenantSetting) { s.ValueType = "string" }, "bounds require value type number"},
		{"min above max", func(s *plugin.TenantSetting) { min := 100.0; s.Min = &min }, "min > max"},
		{"default out of bounds", func(s *plugin.TenantSetting) { s.DefaultValue = "99" }, "default"},
		{"required with empty default", func(s *plugin.TenantSetting) { s.DefaultValue = "" }, "default"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			metas := []plugin.Meta{
				{ID: "system", Name: "系统管理", Builtin: true},
				{ID: "demo", Name: "示例插件"},
			}
			setting := settingFixture()
			tc.mutate(&setting)
			metas[1].TenantSettings = []plugin.TenantSetting{setting}
			err := validateTenantSettings(metas)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}

	dup := settingFixture()
	if err := validateTenantSettings([]plugin.Meta{
		{ID: "demo", Name: "示例插件", TenantSettings: []plugin.TenantSetting{dup, dup}},
	}); err == nil || !strings.Contains(err.Error(), "already declared") {
		t.Fatalf("duplicate declaration err = %v, want 'already declared'", err)
	}
}

func TestTenantSettingsSyncFollowsEnabledState(t *testing.T) {
	repo := newFakeRepo()
	service, err := New(repo, []plugin.Meta{
		{ID: "system", Name: "系统管理", Builtin: true},
		{ID: "demo", Name: "示例插件", TenantSettings: []plugin.TenantSetting{settingFixture()}},
	}, nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("RunStartup: %v", err)
	}
	if len(repo.syncedTenantSettings) != 1 || len(repo.syncedTenantSettings[0]) != 0 {
		t.Fatalf("disabled plugin must not sync settings on startup: %v", repo.syncedTenantSettings)
	}
	if err := service.Enable(context.Background(), "demo"); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	last := repo.syncedTenantSettings[len(repo.syncedTenantSettings)-1]
	if len(last) != 1 || last[0].Key != "demo.maxInvoices" || last[0].OwnerPlugin != "demo" ||
		last[0].Name.ZH != "发票上限" || last[0].Name.EN != "Invoice limit" ||
		last[0].GroupLabel.ZH != "演示插件" || last[0].GroupLabel.EN != "Demo" {
		t.Fatalf("unexpected sync batch: %+v", last)
	}
	if err := service.Disable(context.Background(), "demo"); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if err := service.RunStartup(context.Background()); err != nil {
		t.Fatalf("second RunStartup: %v", err)
	}
	last = repo.syncedTenantSettings[len(repo.syncedTenantSettings)-1]
	if len(last) != 0 {
		t.Fatalf("disabled plugin settings synced after restart: %+v", last)
	}
}
