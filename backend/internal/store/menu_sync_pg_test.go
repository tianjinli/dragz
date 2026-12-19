package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"dragz-admin/backend/internal/menuperm"
)

// TestSyncPermissionMenusRevivesRetiredButtonsAgainstPostgres covers the two
// halves of the permission-button sync that a unit test cannot see:
//
//   - a first sight of a code inserts a button, and the super administrator
//     role is granted it;
//   - a route that disappears retires the button (soft delete) but keeps the
//     grants, and a route that comes back revives the SAME row, so the grants
//     still point at something real.
//
// The second half is what the partial unique index made delicate: with a code
// that tombstones keep, "INSERT ... ON CONFLICT (code)" would have created a
// second row and left the grants behind.
//
// Skipped unless DRAGZ_VERIFY_DSN points at a disposable database.
func TestSyncPermissionMenusRevivesRetiredButtonsAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the permission-button sync test")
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

	// Only the columns the sync touches; the real schema lives in
	// migrations/001_system_init.sql, which this test deliberately does not
	// require.
	for _, statement := range []string{
		`CREATE SCHEMA menu_sync_probe`,
		`SET LOCAL search_path TO menu_sync_probe`,
		`CREATE TABLE sys_menu (
		   id BIGSERIAL PRIMARY KEY,
		   parent_id BIGINT NOT NULL DEFAULT 0,
		   type VARCHAR(16) NOT NULL,
		   name VARCHAR(128) NOT NULL,
		   code VARCHAR(128) NOT NULL,
		   method VARCHAR(16) NOT NULL DEFAULT '',
		   path VARCHAR(255) NOT NULL DEFAULT '',
		   sort INT NOT NULL DEFAULT 0,
		   enabled BOOLEAN NOT NULL DEFAULT TRUE,
		   plugin_id VARCHAR(16) NOT NULL DEFAULT '',
		   managed BOOLEAN NOT NULL DEFAULT FALSE,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   deleted_at TIMESTAMPTZ NULL
		 )`,
		`CREATE UNIQUE INDEX uk_menu_code ON sys_menu (code) WHERE deleted_at IS NULL`,
		// tenant_admin sync joins sys_role; keep a minimal table so boot grant/revoke is a no-op here.
		`CREATE TABLE sys_role (
		   id BIGSERIAL PRIMARY KEY,
		   tenant_id BIGINT NOT NULL,
		   code VARCHAR(64) NOT NULL,
		   deleted_at TIMESTAMPTZ NULL
		 )`,
		// The tenant_admin branch resolves each role's plan from its latest open
		// subscription, so the table has to exist even when no role rows do.
		`CREATE TABLE sys_tenant_subscription (
		   id BIGSERIAL PRIMARY KEY,
		   tenant_id BIGINT NOT NULL,
		   plan_id BIGINT NOT NULL DEFAULT 0,
		   status VARCHAR(16) NOT NULL
		 )`,
		// The live table fills tenant_id from a BEFORE INSERT trigger; the
		// scratch copy takes a default so the sync's bare (role_id, menu_id)
		// insert still works.
		`CREATE TABLE sys_role_menu (
		   tenant_id BIGINT NOT NULL DEFAULT 0,
		   role_id BIGINT NOT NULL,
		   menu_id BIGINT NOT NULL,
		   PRIMARY KEY (role_id, menu_id)
		 )`,
		`CREATE TABLE sys_plan_menu (
		   plan_id BIGINT NOT NULL,
		   menu_id BIGINT NOT NULL,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   created_by BIGINT NOT NULL DEFAULT 0,
		   PRIMARY KEY (plan_id, menu_id)
		 )`,
		`INSERT INTO sys_menu (parent_id, type, name, code) VALUES (0, 'page', '用户管理', 'system_user')`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			t.Fatalf("prepare schema (%s): %v", statement, err)
		}
	}

	// Run the sync on the transaction's connection so the scratch schema and
	// the rollback apply to it.
	sync := func(buttons []menuperm.Button) error {
		return syncPermissionMenus(ctx, tx, buttons)
	}

	var pageID uint64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM sys_menu WHERE code = 'system_user'`).Scan(&pageID); err != nil {
		t.Fatalf("page id: %v", err)
	}

	button := menuperm.Button{
		Code:     "system:user:create",
		Name:     "新增用户",
		Method:   "POST",
		Path:     "/api/system/users",
		ParentID: pageID,
		Sort:     1,
	}

	if err := sync([]menuperm.Button{button}); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	var firstID uint64
	var managed, enabled bool
	if err := tx.QueryRowContext(ctx,
		`SELECT id, managed, enabled FROM sys_menu WHERE code = $1`, button.Code).
		Scan(&firstID, &managed, &enabled); err != nil {
		t.Fatalf("read inserted button: %v", err)
	}
	if !managed || !enabled {
		t.Fatalf("inserted button has managed=%v enabled=%v, want true/true", managed, enabled)
	}
	var grants int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_role_menu WHERE role_id = 1 AND menu_id = $1`, firstID).Scan(&grants); err != nil {
		t.Fatalf("count grants: %v", err)
	}
	if grants != 1 {
		t.Fatalf("super administrator role was granted %d times, want 1", grants)
	}

	// The route disappears: the button is retired but keeps its grants.
	if err := sync(nil); err != nil {
		t.Fatalf("retire sync: %v", err)
	}
	var retiredAt *time.Time
	var retiredEnabled bool
	if err := tx.QueryRowContext(ctx,
		`SELECT deleted_at, enabled FROM sys_menu WHERE id = $1`, firstID).
		Scan(&retiredAt, &retiredEnabled); err != nil {
		t.Fatalf("read retired button: %v", err)
	}
	if retiredAt == nil || retiredEnabled {
		t.Fatalf("retired button has deleted_at=%v enabled=%v, want a timestamp and false", retiredAt, retiredEnabled)
	}

	// The route comes back: the same row is revived, so the grant still counts.
	if err := sync([]menuperm.Button{button}); err != nil {
		t.Fatalf("re-add sync: %v", err)
	}
	var revivedID uint64
	var revivedAt *time.Time
	var revivedEnabled bool
	if err := tx.QueryRowContext(ctx,
		`SELECT id, deleted_at, enabled FROM sys_menu WHERE code = $1`, button.Code).
		Scan(&revivedID, &revivedAt, &revivedEnabled); err != nil {
		t.Fatalf("read revived button: %v", err)
	}
	if revivedID != firstID {
		t.Fatalf("re-added route created a new row (%d) instead of reviving %d; the grants would have been orphaned", revivedID, firstID)
	}
	if revivedAt != nil || !revivedEnabled {
		t.Fatalf("revived button has deleted_at=%v enabled=%v, want NULL and true", revivedAt, revivedEnabled)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_role_menu WHERE role_id = 1 AND menu_id = $1`, firstID).Scan(&grants); err != nil {
		t.Fatalf("recount grants: %v", err)
	}
	if grants != 1 {
		t.Fatalf("revived button lost its grant (count=%d)", grants)
	}

	// An administrator's on/off choice survives a restart: the sync keeps the
	// status of a live row, and only a tombstone comes back enabled.
	if _, err := tx.ExecContext(ctx, `UPDATE sys_menu SET enabled = FALSE WHERE id = $1`, firstID); err != nil {
		t.Fatalf("disable button: %v", err)
	}
	if err := sync([]menuperm.Button{button}); err != nil {
		t.Fatalf("sync after disabling: %v", err)
	}
	var keptEnabled bool
	if err := tx.QueryRowContext(ctx,
		`SELECT enabled FROM sys_menu WHERE id = $1`, firstID).Scan(&keptEnabled); err != nil {
		t.Fatalf("read kept enabled: %v", err)
	}
	if keptEnabled {
		t.Fatalf("live button enabled = %v after a re-sync, want false (the administrator's choice must survive)", keptEnabled)
	}

	// A code split out of a shared permission inherits the shared button's
	// role and plan grants on first insert, so existing roles and plans keep
	// the access the shared code implied.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sys_role_menu (tenant_id, role_id, menu_id) VALUES (7, 2, $1)`, firstID); err != nil {
		t.Fatalf("seed role grant: %v", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO sys_plan_menu (plan_id, menu_id) VALUES (1, $1)`, firstID); err != nil {
		t.Fatalf("seed plan grant: %v", err)
	}
	split := menuperm.Button{
		Code:      "system:user:detail",
		Name:      "查看用户详情",
		Method:    "GET",
		Path:      "/api/system/users/:id",
		ParentID:  pageID,
		Sort:      2,
		GrantFrom: button.Code,
	}
	if err := sync([]menuperm.Button{button, split}); err != nil {
		t.Fatalf("split sync: %v", err)
	}
	var splitID uint64
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM sys_menu WHERE code = $1`, split.Code).Scan(&splitID); err != nil {
		t.Fatalf("read split button: %v", err)
	}
	var roleGranted, planGranted int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_role_menu WHERE role_id = 2 AND menu_id = $1`, splitID).Scan(&roleGranted); err != nil {
		t.Fatalf("count split role grant: %v", err)
	}
	if roleGranted != 1 {
		t.Fatalf("split button inherited %d role grants, want 1", roleGranted)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_plan_menu WHERE plan_id = 1 AND menu_id = $1`, splitID).Scan(&planGranted); err != nil {
		t.Fatalf("count split plan grant: %v", err)
	}
	if planGranted != 1 {
		t.Fatalf("split button inherited %d plan grants, want 1", planGranted)
	}

	// Retiring the source button prunes its plan binding while leaving role
	// grants for revival. A stale sys_plan_menu row would otherwise make the
	// next plan edit fail validation with ErrPlanMenuInvalid.
	if err := sync([]menuperm.Button{split}); err != nil {
		t.Fatalf("retire source sync: %v", err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_plan_menu WHERE plan_id = 1 AND menu_id = $1`, firstID).Scan(&planGranted); err != nil {
		t.Fatalf("count retired plan binding: %v", err)
	}
	if planGranted != 0 {
		t.Fatalf("retired button kept %d plan bindings, want 0", planGranted)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_plan_menu WHERE plan_id = 1 AND menu_id = $1`, splitID).Scan(&planGranted); err != nil {
		t.Fatalf("count split plan binding after retire: %v", err)
	}
	if planGranted != 1 {
		t.Fatalf("split button lost its plan binding after retiring the source (count=%d)", planGranted)
	}

	// Revoking an inherited grant and re-syncing must not re-grant it: the
	// copy runs on INSERT only.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM sys_role_menu WHERE role_id = 2 AND menu_id = $1`, splitID); err != nil {
		t.Fatalf("revoke split grant: %v", err)
	}
	if err := sync([]menuperm.Button{button, split}); err != nil {
		t.Fatalf("re-sync split: %v", err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_role_menu WHERE role_id = 2 AND menu_id = $1`, splitID).Scan(&roleGranted); err != nil {
		t.Fatalf("recount split role grant: %v", err)
	}
	if roleGranted != 0 {
		t.Fatalf("revoked split grant came back after re-sync (count=%d)", roleGranted)
	}

	// A code a live page owns is never hijacked.
	err = sync([]menuperm.Button{{Code: "system_user", Name: "冒名", ParentID: 0}})
	if !errors.Is(err, ErrMenuCodeTaken) {
		t.Fatalf("syncing a code owned by a page returned %v, want ErrMenuCodeTaken", err)
	}
}
