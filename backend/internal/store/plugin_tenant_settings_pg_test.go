package store

import (
	"context"
	"os"
	"testing"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

// TestPluginTenantSettingsAgainstPostgres exercises the declarative plugin
// tenant-settings lifecycle (sync, enabled filter, tenant override, pruning,
// uninstall cleanup, owner conflict) against real SQL. It is skipped unless
// DRAGZ_VERIFY_DSN points at a disposable database.
func TestPluginTenantSettingsAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping plugin tenant settings test")
	}
	db, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, statement := range []string{
		`DROP TABLE IF EXISTS sys_config_log, sys_tenant_config, sys_config, sys_plugin, sys_plugin_migration, sys_role_menu, sys_menu`,
		`CREATE TABLE sys_config (
		   id BIGSERIAL PRIMARY KEY,
		   config_group VARCHAR(64) NOT NULL,
		   config_key VARCHAR(128) NOT NULL UNIQUE,
		   name VARCHAR(128) NOT NULL,
		   value_type VARCHAR(32) NOT NULL DEFAULT 'string',
		   config_value TEXT NOT NULL,
		   default_value TEXT,
		   is_secret BOOLEAN NOT NULL DEFAULT FALSE,
		   is_readonly BOOLEAN NOT NULL DEFAULT FALSE,
		   effect_mode VARCHAR(32) NOT NULL DEFAULT 'immediate',
		   remark VARCHAR(500) NOT NULL DEFAULT '',
		   tenant_overridable BOOLEAN NOT NULL DEFAULT FALSE,
		   owner_plugin VARCHAR(32) NOT NULL DEFAULT '',
		   plugin_meta JSONB NOT NULL DEFAULT '{}'::jsonb,
		   updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		 )`,
		`CREATE TABLE sys_tenant_config (
		   id BIGSERIAL PRIMARY KEY,
		   tenant_id BIGINT NOT NULL,
		   config_group VARCHAR(64) NOT NULL,
		   config_key VARCHAR(128) NOT NULL,
		   config_value TEXT NOT NULL,
		   updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   updated_by BIGINT NOT NULL DEFAULT 0,
		   CONSTRAINT uk_tenant_config_key UNIQUE (tenant_id, config_key)
		 )`,
		`CREATE TABLE sys_config_log (
		   id BIGSERIAL PRIMARY KEY,
		   tenant_id BIGINT NOT NULL DEFAULT 0,
		   config_type VARCHAR(32) NOT NULL,
		   config_key VARCHAR(128) NOT NULL,
		   operator_id BIGINT NOT NULL DEFAULT 0,
		   before_json JSONB,
		   after_json JSONB,
		   created_by BIGINT NOT NULL DEFAULT 0
		 )`,
		`CREATE TABLE sys_plugin (
		   plugin_id VARCHAR(16) PRIMARY KEY,
		   enabled BOOLEAN NOT NULL DEFAULT FALSE
		 )`,
		// UninstallPlugin also clears the migration and menu catalogs; mirror
		// the columns its DELETE statements touch so the full path runs here.
		`CREATE TABLE sys_plugin_migration (
		   plugin_id VARCHAR(16) NOT NULL,
		   version VARCHAR(32) NOT NULL,
		   PRIMARY KEY (plugin_id, version)
		 )`,
		`CREATE TABLE sys_menu (
		   id BIGSERIAL PRIMARY KEY,
		   code VARCHAR(64) NOT NULL DEFAULT '',
		   plugin_id VARCHAR(16) NOT NULL DEFAULT ''
		 )`,
		`CREATE TABLE sys_role_menu (
		   role_id BIGINT NOT NULL,
		   menu_id BIGINT NOT NULL,
		   PRIMARY KEY (role_id, menu_id)
		 )`,
		`INSERT INTO sys_plugin (plugin_id, enabled) VALUES ('demo', TRUE), ('other', TRUE)`,
		`INSERT INTO sys_plugin_migration (plugin_id, version) VALUES ('demo', '001')`,
		`INSERT INTO sys_menu (code, plugin_id) VALUES ('demo_page', 'demo')`,
		`INSERT INTO sys_role_menu (role_id, menu_id) SELECT 1, id FROM sys_menu WHERE plugin_id = 'demo'`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("prepare (%s): %v", statement[:min(40, len(statement))], err)
		}
	}

	pluginRepo := NewPluginRepository(db)
	authRepo := NewAuthRepository(db)
	demoPlugins := []string{"demo"}
	min, max := 0.0, 60.0
	entry := TenantSettingEntry{
		OwnerPlugin:  "demo",
		Key:          "demo.maxInvoices",
		Group:        "demo",
		Name:         BilingualText{ZH: "发票上限", EN: "Invoice limit"},
		Remark:       BilingualText{ZH: "每月上限", EN: "Monthly limit"},
		GroupLabel:   BilingualText{ZH: "演示插件", EN: "Demo"},
		ValueType:    "number",
		DefaultValue: "10",
		Required:     true,
		Min:          &min,
		Max:          &max,
	}
	if err := pluginRepo.SyncTenantSettings(ctx, demoPlugins, []TenantSettingEntry{entry}); err != nil {
		t.Fatalf("sync: %v", err)
	}

	tenantCtx := ctxkey.WithRLSBypass(ctxkey.WithTenantID(ctx, 1), true)
	items, err := authRepo.ListTenantOverrides(tenantCtx)
	if err != nil {
		t.Fatalf("list overrides: %v", err)
	}
	if len(items) != 1 || items[0].Key != "demo.maxInvoices" ||
		items[0].NameLabels.ZH != "发票上限" || items[0].NameLabels.EN != "Invoice limit" ||
		items[0].GroupLabels.ZH != "演示插件" || items[0].GroupLabels.EN != "Demo" ||
		items[0].Min == nil || *items[0].Min != 0 || items[0].Max == nil || *items[0].Max != 60 ||
		!items[0].Required {
		t.Fatalf("unexpected plugin setting: %+v", items)
	}

	if err := authRepo.UpsertTenantOverride(tenantCtx, "demo.maxInvoices", "25", 7); err != nil {
		t.Fatalf("upsert override: %v", err)
	}
	value, err := authRepo.EffectiveConfigValue(tenantCtx, "demo.maxInvoices")
	if err != nil || value != "25" {
		t.Fatalf("effective = %q, err = %v, want 25", value, err)
	}

	// Disabling the plugin hides its setting (and blocks writes) without
	// deleting the override, so re-enabling is lossless.
	if _, err := db.ExecContext(ctx, `UPDATE sys_plugin SET enabled = FALSE WHERE plugin_id = 'demo'`); err != nil {
		t.Fatalf("disable demo: %v", err)
	}
	items, err = authRepo.ListTenantOverrides(tenantCtx)
	if err != nil {
		t.Fatalf("list disabled: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("disabled plugin settings still visible: %+v", items)
	}
	if err := authRepo.UpsertTenantOverride(tenantCtx, "demo.maxInvoices", "30", 7); err == nil {
		t.Fatal("writing a disabled plugin setting must fail")
	}
	if _, err := db.ExecContext(ctx, `UPDATE sys_plugin SET enabled = TRUE WHERE plugin_id = 'demo'`); err != nil {
		t.Fatalf("enable demo: %v", err)
	}
	value, err = authRepo.EffectiveConfigValue(tenantCtx, "demo.maxInvoices")
	if err != nil || value != "25" {
		t.Fatalf("effective after re-enable = %q, err = %v, want 25", value, err)
	}

	// Another plugin cannot hijack the key.
	conflict := entry
	conflict.OwnerPlugin = "other"
	if err := pluginRepo.SyncTenantSettings(ctx, demoPlugins, []TenantSettingEntry{conflict}); err == nil {
		t.Fatal("cross-plugin key ownership conflict must fail")
	}

	// Pruning drops keys no longer declared together with their overrides.
	if err := pluginRepo.SyncTenantSettings(ctx, demoPlugins, nil); err != nil {
		t.Fatalf("sync empty: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sys_config WHERE owner_plugin = 'demo'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("stale config rows = %d, err = %v", count, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sys_tenant_config`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("stale overrides = %d, err = %v", count, err)
	}

	// Uninstall removes config, overrides and the plugin's catalog rows in one transaction.
	if err := pluginRepo.SyncTenantSettings(ctx, demoPlugins, []TenantSettingEntry{entry}); err != nil {
		t.Fatalf("re-sync: %v", err)
	}
	if err := authRepo.UpsertTenantOverride(tenantCtx, "demo.maxInvoices", "40", 7); err != nil {
		t.Fatalf("upsert before uninstall: %v", err)
	}
	if err := pluginRepo.UninstallPlugin(ctx, "demo", nil); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	for _, check := range []struct {
		query string
		what  string
	}{
		{`SELECT count(*) FROM sys_config WHERE owner_plugin = 'demo'`, "post-uninstall config rows"},
		{`SELECT count(*) FROM sys_tenant_config`, "post-uninstall overrides"},
		{`SELECT count(*) FROM sys_plugin_migration WHERE plugin_id = 'demo'`, "post-uninstall migration rows"},
		{`SELECT count(*) FROM sys_menu WHERE plugin_id = 'demo'`, "post-uninstall menus"},
		{`SELECT count(*) FROM sys_role_menu`, "post-uninstall grants"},
	} {
		if err := db.QueryRowContext(ctx, check.query).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s = %d, err = %v", check.what, count, err)
		}
	}
}
