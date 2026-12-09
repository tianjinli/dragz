package store

import (
	"context"
	"os"
	"testing"
	"time"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// TestDisabledButtonKeepsPermissionAgainstPostgres pins the rule that
// sys_menu.status is a display flag only: disabling a button hides it from the
// admin list but must not remove it from /auth/codes or from the Casbin policy
// set. Revocation is expressed by deleting the grant.
//
// Skipped unless DRAGZ_VERIFY_DSN points at a disposable database.
func TestDisabledButtonKeepsPermissionAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the disabled-button permission test")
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
		`CREATE SCHEMA permission_probe`,
		`SET LOCAL search_path TO permission_probe`,
		`CREATE TABLE sys_menu (
		   id BIGSERIAL PRIMARY KEY,
		   type VARCHAR(16) NOT NULL,
		   code VARCHAR(128) NOT NULL,
		   enabled BOOLEAN NOT NULL DEFAULT TRUE,
		   plugin_id VARCHAR(16) NOT NULL DEFAULT '',
		   deleted_at TIMESTAMPTZ NULL
		 )`,
		`CREATE TABLE sys_role (
		   id BIGSERIAL PRIMARY KEY,
		   tenant_id BIGINT NOT NULL,
		   enabled BOOLEAN NOT NULL DEFAULT TRUE,
		   deleted_at TIMESTAMPTZ NULL
		 )`,
		`CREATE TABLE sys_user_role (
		   user_id BIGINT NOT NULL,
		   role_id BIGINT NOT NULL,
		   tenant_id BIGINT NOT NULL,
		   PRIMARY KEY (user_id, role_id)
		 )`,
		`CREATE TABLE sys_role_menu (
		   tenant_id BIGINT NOT NULL,
		   role_id BIGINT NOT NULL,
		   menu_id BIGINT NOT NULL,
		   PRIMARY KEY (role_id, menu_id)
		 )`,
		`CREATE TABLE sys_plugin (
		   plugin_id VARCHAR(16) PRIMARY KEY,
		   enabled BOOLEAN NOT NULL DEFAULT FALSE
		 )`,
		// One granted button that an administrator switched off.
		`INSERT INTO sys_menu (id, type, code, enabled) VALUES (1, 'button', 'system:user:create', FALSE)`,
		`INSERT INTO sys_role (id, tenant_id, enabled) VALUES (1, 7, TRUE)`,
		`INSERT INTO sys_user_role (user_id, role_id, tenant_id) VALUES (42, 1, 7)`,
		`INSERT INTO sys_role_menu (tenant_id, role_id, menu_id) VALUES (7, 1, 1)`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			t.Fatalf("prepare (%s): %v", statement, err)
		}
	}

	q := sqlcstore.New(tx)
	codes, err := q.ListUserPermissionCodes(ctx, sqlcstore.ListUserPermissionCodesParams{
		UserID: 42, TenantID: 7,
	})
	if err != nil {
		t.Fatalf("ListUserPermissionCodes: %v", err)
	}
	if len(codes) != 1 || codes[0] != "system:user:create" {
		t.Fatalf("/auth/codes for a disabled granted button = %#v, want [system:user:create]", codes)
	}

	policies, err := q.ListCasbinPolicies(ctx)
	if err != nil {
		t.Fatalf("ListCasbinPolicies: %v", err)
	}
	if len(policies) != 1 || policies[0].Code != "system:user:create" || policies[0].TenantID != 7 {
		t.Fatalf("casbin policies = %#v, want one system:user:create row for tenant 7", policies)
	}

	// The grant is what decides: removing it (and not the status flag) revokes.
	if _, err := tx.ExecContext(ctx, `DELETE FROM sys_role_menu WHERE menu_id = 1`); err != nil {
		t.Fatalf("revoke grant: %v", err)
	}
	codes, err = q.ListUserPermissionCodes(ctx, sqlcstore.ListUserPermissionCodesParams{
		UserID: 42, TenantID: 7,
	})
	if err != nil {
		t.Fatalf("ListUserPermissionCodes after revoke: %v", err)
	}
	if len(codes) != 0 {
		t.Fatalf("codes after deleting the grant = %#v, want none", codes)
	}
}
