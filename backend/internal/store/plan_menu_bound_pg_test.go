package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// TestPlanMenuBoundExcludesPlatformConsole covers the rule that a plan cannot
// carry the platform console: those pages write tables without a tenant_id and
// their routes are Platform-gated, so binding them must not produce an
// entitlement.
//
// Skipped unless DRAGZ_VERIFY_DSN points at a disposable database.
func TestPlanMenuBoundExcludesPlatformConsole(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the plan menu bound test")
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

	setupPlanBoundProbe(t, ctx, tx)

	// ids: 1 platform dir / 2 platform page / 3 platform button
	//      4 settings dir / 5 members page / 6 members button
	bound, err := resolveMenuBound(ctx, tx, 1)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	got := make(map[uint64]bool, len(bound))
	for _, id := range bound {
		got[id] = true
	}
	if got[1] || got[2] || got[3] {
		t.Fatalf("platform console leaked into the bound: %v", bound)
	}
	// The bound page, its explicitly bound button, and the ancestor that makes
	// the tree render.
	for _, want := range []uint64{4, 5, 6} {
		if !got[want] {
			t.Fatalf("bound %v is missing %d", bound, want)
		}
	}

	// A button under a bound page is NOT implied: only explicit rows count.
	if _, err := tx.ExecContext(ctx, `DELETE FROM sys_plan_menu WHERE plan_id = 1`); err != nil {
		t.Fatalf("clear binding: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sys_plan_menu (plan_id, menu_id) VALUES (1, 5)`); err != nil {
		t.Fatalf("bind page only: %v", err)
	}
	explicit, err := resolveMenuBound(ctx, tx, 1)
	if err != nil {
		t.Fatalf("resolve explicit: %v", err)
	}
	explicitGot := make(map[uint64]bool, len(explicit))
	for _, id := range explicit {
		explicitGot[id] = true
	}
	if explicitGot[6] {
		t.Fatalf("unbound button leaked into the bound: %v", explicit)
	}
	if !explicitGot[4] || !explicitGot[5] {
		t.Fatalf("bound page or ancestor missing: %v", explicit)
	}

	// A plan that binds only platform rows has no legal roots left: the
	// resolver falls back to the built-in tenant page set instead of handing
	// the console over.
	if _, err := tx.ExecContext(ctx, `DELETE FROM sys_plan_menu WHERE plan_id = 1`); err != nil {
		t.Fatalf("clear binding: %v", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sys_plan_menu (plan_id, menu_id) VALUES (1, 2)`); err != nil {
		t.Fatalf("bind platform page: %v", err)
	}
	fallback, err := resolveMenuBound(ctx, tx, 1)
	if err != nil {
		t.Fatalf("resolve fallback: %v", err)
	}
	fallbackGot := make(map[uint64]bool, len(fallback))
	for _, id := range fallback {
		if id == 1 || id == 2 || id == 3 {
			t.Fatalf("platform console leaked through the fallback: %v", fallback)
		}
		fallbackGot[id] = true
	}
	// The fallback keeps the historical page-to-descendants expansion, so the
	// built-in tenant page still brings its button.
	for _, want := range []uint64{4, 5, 6} {
		if !fallbackGot[want] {
			t.Fatalf("fallback %v is missing %d", fallback, want)
		}
	}
}

// TestValidatePlanMenusRejectsPlatformConsole keeps the mistake visible at the
// API boundary instead of silently dropping the binding.
func TestValidatePlanMenusRejectsPlatformConsole(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the plan menu validation test")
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

	setupPlanBoundProbe(t, ctx, tx)

	if _, err := validatePlanMenus(ctx, tx, []uint64{5}, nil); err != nil {
		t.Fatalf("tenant page refused: %v", err)
	}
	for _, id := range []uint64{1, 2, 3} {
		_, err := validatePlanMenus(ctx, tx, []uint64{id}, nil)
		if !errors.Is(err, ErrPlanMenuPlatform) {
			t.Fatalf("menu %d: err = %v, want ErrPlanMenuPlatform", id, err)
		}
	}
}

// setupPlanBoundProbe builds the two tables the bound resolver reads. They are
// TEMP tables on purpose: the resolver queries unqualified names on the same
// connection, pg_temp resolves ahead of public, and the test needs no CREATE
// rights on the database beyond what a normal migration role has.
func setupPlanBoundProbe(t *testing.T, ctx context.Context, tx *Tx) {
	t.Helper()
	for _, statement := range []string{
		`CREATE TEMP TABLE sys_menu (
		   id BIGSERIAL PRIMARY KEY,
		   parent_id BIGINT NOT NULL DEFAULT 0,
		   type VARCHAR(16) NOT NULL,
		   name VARCHAR(128) NOT NULL,
		   code VARCHAR(128) NOT NULL,
		   plugin_id VARCHAR(64) NOT NULL DEFAULT '',
		   enabled BOOLEAN NOT NULL DEFAULT TRUE,
		   deleted_at TIMESTAMPTZ NULL
		 ) ON COMMIT DROP`,
		`CREATE TEMP TABLE sys_plugin (
		   plugin_id VARCHAR(64) PRIMARY KEY,
		   enabled BOOLEAN NOT NULL DEFAULT TRUE
		 ) ON COMMIT DROP`,
		`CREATE TEMP TABLE sys_plan_menu (
		   plan_id BIGINT NOT NULL,
		   menu_id BIGINT NOT NULL,
		   PRIMARY KEY (plan_id, menu_id)
		 ) ON COMMIT DROP`,
		`INSERT INTO sys_menu (id, parent_id, type, name, code) VALUES
		   (1, 0, 'directory', '平台管理', 'platform'),
		   (2, 1, 'page',      '菜单管理', 'system_menu'),
		   (3, 2, 'button',    '菜单管理', 'system:menu:manage'),
		   (4, 0, 'directory', '系统管理', 'settings'),
		   (5, 4, 'page',      '成员管理', 'system_member'),
		   (6, 5, 'button',    '成员查询', 'system:member:query')`,
		`SELECT setval('sys_menu_id_seq', 6)`,
		`INSERT INTO sys_plan_menu (plan_id, menu_id) VALUES (1, 2), (1, 5), (1, 6)`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			t.Fatalf("setup %q: %v", statement, err)
		}
	}
}
