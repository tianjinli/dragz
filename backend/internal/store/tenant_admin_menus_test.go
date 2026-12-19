package store

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestTenantAdminPageCodesAllowlist(t *testing.T) {
	codes := tenantAdminPageCodes()
	want := map[string]bool{
		"dashboard": true, "system_member": true, "system_invite": true,
		"system_department": true,
		"system_position":   true, "system_role": true,
		"system_notice": true,
		"system_file":   true, "system_online": true,
		"system_mail_log":  true,
		"system_login_log": true, "system_operation_log": true,
		"system_tenant_config": true,
	}
	if len(codes) != len(want) {
		t.Fatalf("allowlist length %d, want %d: %v", len(codes), len(want), codes)
	}
	for _, code := range codes {
		if !want[code] {
			t.Fatalf("unexpected allowlist code %q", code)
		}
	}
	for _, blocked := range []string{
		"system_user", "system_menu", "system_dict", "system_storage",
		"system_plugin", "tools",
		"my_messages", "system_file_recycle", "system_token", "system_webhook",
		"platform", "organization", "settings", "operations", "platform_tenants",
	} {
		for _, code := range codes {
			if code == blocked {
				t.Fatalf("allowlist must not list %q (directories or excluded pages)", blocked)
			}
		}
	}
}

// TestSyncTenantAdminRoleMenusAllowlistAgainstPostgres seeds a tenant_admin
// role with both plan-bound and forbidden menus, then checks boot sync keeps
// the former (plus ancestor directories and button children) and revokes the
// latter. The plan bound replaces the old hard-coded allowlist, so the fixture
// binds a plan to the same pages that used to be allowlisted.
func TestSyncTenantAdminRoleMenusAllowlistAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping tenant_admin allowlist sync test")
	}

	db, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, statement := range []string{
		`CREATE SCHEMA tenant_admin_menu_probe`,
		`SET LOCAL search_path TO tenant_admin_menu_probe`,
		`CREATE TABLE sys_menu (
		   id BIGSERIAL PRIMARY KEY,
		   parent_id BIGINT NOT NULL DEFAULT 0,
		   type VARCHAR(16) NOT NULL,
		   name VARCHAR(128) NOT NULL,
		   code VARCHAR(128) NOT NULL,
		   enabled BOOLEAN NOT NULL DEFAULT TRUE,
		   deleted_at TIMESTAMPTZ NULL
		 )`,
		`CREATE TABLE sys_role (
		   id BIGSERIAL PRIMARY KEY,
		   tenant_id BIGINT NOT NULL,
		   code VARCHAR(64) NOT NULL,
		   deleted_at TIMESTAMPTZ NULL
		 )`,
		`CREATE TABLE sys_role_menu (
		   tenant_id BIGINT NOT NULL,
		   role_id BIGINT NOT NULL,
		   menu_id BIGINT NOT NULL,
		   PRIMARY KEY (role_id, menu_id)
		 )`,
		`CREATE TABLE sys_plan_menu (
		   plan_id BIGINT NOT NULL,
		   menu_id BIGINT NOT NULL,
		   PRIMARY KEY (plan_id, menu_id)
		 )`,
		`CREATE TABLE sys_tenant_subscription (
		   id BIGSERIAL PRIMARY KEY,
		   tenant_id BIGINT NOT NULL,
		   plan_id BIGINT NOT NULL,
		   status VARCHAR(16) NOT NULL
		 )`,
		`INSERT INTO sys_menu (id, parent_id, type, name, code) VALUES
		   (10, 0, 'directory', '组织权限', 'organization'),
		   (11, 10, 'page', '用户管理', 'system_user'),
		   (14, 10, 'page', '角色管理', 'system_role'),
		   (15, 10, 'page', '菜单管理', 'system_menu'),
		   (20, 0, 'directory', '系统管理', 'settings'),
		   (70, 0, 'directory', '平台', 'platform'),
		   (71, 70, 'page', '租户', 'platform_tenants'),
		   (73, 20, 'page', '成员管理', 'system_member')`,
		`INSERT INTO sys_menu (id, parent_id, type, name, code) VALUES
		   (160, 73, 'button', '查询成员', 'system:member:query'),
		   (161, 73, 'button', '删除成员', 'system:member:delete')`,
		`INSERT INTO sys_role (id, tenant_id, code) VALUES (9, 2, 'tenant_admin')`,
		`INSERT INTO sys_role_menu (tenant_id, role_id, menu_id) VALUES
		   (2, 9, 11), (2, 9, 14), (2, 9, 15), (2, 9, 73), (2, 9, 71)`,
		// Plan 5 explicitly binds two pages (角色管理, 成员管理) and one button
		// under 成员管理. The bound adds ancestor directories for tree shape,
		// must not leak sibling pages, and must not imply the unbound sibling
		// button 161.
		`INSERT INTO sys_plan_menu (plan_id, menu_id) VALUES (5, 14), (5, 73), (5, 160)`,
		`INSERT INTO sys_tenant_subscription (tenant_id, plan_id, status) VALUES (2, 5, 'active')`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			t.Fatalf("prepare (%s): %v", statement, err)
		}
	}

	if err := syncTenantAdminRoleMenus(ctx, tx); err != nil {
		t.Fatalf("sync: %v", err)
	}

	assertGranted := func(code string, want bool) {
		t.Helper()
		var n int
		if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM sys_role_menu rm
INNER JOIN sys_menu m ON m.id = rm.menu_id
WHERE rm.role_id = 9 AND m.code = $1`, code).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", code, err)
		}
		got := n > 0
		if got != want {
			t.Fatalf("grant for %q = %v, want %v", code, got, want)
		}
	}

	assertGranted("system_member", true)
	assertGranted("system:member:query", true)
	assertGranted("system:member:delete", false) // unbound button stays out
	assertGranted("system_role", true)
	assertGranted("organization", true) // ancestor of role/dept pages
	assertGranted("settings", true)     // ancestor of system_member since migration 069
	assertGranted("system_user", false)
	assertGranted("system_menu", false)
	assertGranted("platform_tenants", false)
	// The platform console subtree is excluded from every branch, even when a
	// plan names one of its pages: those routes are Platform-gated and write
	// tables without tenant_id, so a binding there is a misconfiguration.
	assertGranted("platform", false)

	if err := grantTenantAdminRoleMenus(ctx, tx, 3, 9, 5); err != nil {
		t.Fatalf("grant one role: %v", err)
	}
	assertGranted("system_member", true)

	// A disabled page is still part of the allowlist: status only hides a node
	// from the sidebar, so the boot sync must not revoke its grants.
	if _, err := tx.ExecContext(ctx, `UPDATE sys_menu SET enabled = FALSE WHERE id = 73`); err != nil {
		t.Fatalf("disable page: %v", err)
	}
	if err := syncTenantAdminRoleMenus(ctx, tx); err != nil {
		t.Fatalf("sync after disabling a page: %v", err)
	}
	assertGranted("system_member", true)
	assertGranted("system:member:query", true)

	// A freshly provisioned role gets the disabled page too.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sys_role (id, tenant_id, code) VALUES (10, 4, 'tenant_admin')`); err != nil {
		t.Fatalf("insert second role: %v", err)
	}
	if err := grantTenantAdminRoleMenus(ctx, tx, 4, 10, 5); err != nil {
		t.Fatalf("grant the second role: %v", err)
	}
	var seeded int
	if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM sys_role_menu rm
INNER JOIN sys_menu m ON m.id = rm.menu_id
WHERE rm.role_id = 10 AND m.code = 'system_member'`).Scan(&seeded); err != nil {
		t.Fatalf("count seeded page: %v", err)
	}
	if seeded == 0 {
		t.Fatal("a disabled page must still be granted to a new tenant_admin role")
	}
}
