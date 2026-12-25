package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestListPlanVersionsMapsSnapshots(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT 1 FROM sys_plan WHERE id = \$1`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(1))
	createdAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`FROM sys_plan_version v`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "version", "snapshot", "created_at", "operator"}).
			AddRow(uint64(102), 2, []byte(`{"planId":7,"code":"pro","name":"Pro","version":2,"entitlements":{"quota.seats":"50","quota.storage_bytes":"1073741824","quota.api_calls":"900"},"menus":[12,5]}`), createdAt, "Admin").
			AddRow(uint64(101), 1, []byte(`{"planId":7,"code":"pro","name":"Pro","version":1,"entitlements":{"quota.seats":"10"}}`), createdAt, ""))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	items, err := repo.ListPlanVersions(context.Background(), 7)
	if err != nil {
		t.Fatalf("ListPlanVersions: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("len = %d, want 2", len(items))
	}

	newest := items[0]
	if newest.ID != 102 || newest.Version != 2 || newest.Code != "pro" || newest.Name != "Pro" {
		t.Fatalf("newest identity = %+v", newest)
	}
	if newest.Operator != "Admin" || !newest.CreatedAt.Equal(createdAt) {
		t.Fatalf("newest operator/createdAt = %q / %v", newest.Operator, newest.CreatedAt)
	}
	if newest.Seats != 50 || newest.StorageBytes != 1<<30 {
		t.Fatalf("newest derived quotas = %d / %d", newest.Seats, newest.StorageBytes)
	}
	if len(newest.Entitlements) != 3 ||
		newest.Entitlements[0].Key != "quota.api_calls" ||
		newest.Entitlements[1].Key != "quota.seats" ||
		newest.Entitlements[2].Key != "quota.storage_bytes" {
		t.Fatalf("newest entitlements not sorted: %+v", newest.Entitlements)
	}
	if len(newest.Menus) != 2 || newest.Menus[0] != 12 || newest.Menus[1] != 5 {
		t.Fatalf("newest menus = %v", newest.Menus)
	}

	oldest := items[1]
	if oldest.Menus == nil || len(oldest.Menus) != 0 {
		t.Fatalf("old snapshot menus = %#v, want empty slice", oldest.Menus)
	}
	if oldest.Seats != 10 || oldest.StorageBytes != 0 {
		t.Fatalf("old derived quotas = %d / %d", oldest.Seats, oldest.StorageBytes)
	}
}

func TestListPlanVersionsMissingPlan(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT 1 FROM sys_plan WHERE id = \$1`).
		WithArgs(uint64(404)).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}))
	mock.ExpectRollback()

	repo := NewTenantRepository(&DB{DB: db})
	_, err = repo.ListPlanVersions(context.Background(), 404)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// TestPlanVersionsRecordCatalogChanges covers the live flow: a new plan seeds
// v1 with its menu binding and creator, and an entitlement edit bumps it to v2
// while keeping the menu binding in the new snapshot.
//
// Skipped unless DRAGZ_VERIFY_DSN points at a disposable database. Each
// repository call opens its own platform transaction, so the probe shape lives
// in a dedicated schema selected by search_path on every connection: unlike
// session TEMP tables, it stays visible even when the pool or a connection
// multiplexer hands different transactions to different backend sessions, and
// it is dropped on cleanup. Roles without CREATE on the database fall back to
// TEMP tables pinned to a single connection.
func TestPlanVersionsRecordCatalogChanges(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the plan version test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	schema := fmt.Sprintf("plan_version_probe_%d", time.Now().UnixNano())
	bootstrap, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open bootstrap: %v", err)
	}
	t.Cleanup(func() {
		_, _ = bootstrap.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS `+schema+` CASCADE`)
		_ = bootstrap.Close()
	})

	createTable := "CREATE TABLE "
	targetDSN := dsn
	if _, err := bootstrap.ExecContext(ctx, `CREATE SCHEMA `+schema); err == nil {
		targetDSN = dsnWithSearchPath(t, dsn, schema)
	} else {
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("create probe schema: %v", err)
		}
		createTable = "CREATE TEMP TABLE "
	}

	db, err := OpenPostgres(targetDSN)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if createTable == "CREATE TEMP TABLE " {
		// TEMP tables are per session; pin the pool to one connection.
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
		db.SetConnMaxLifetime(0)
	}

	preparePlanVersionProbe(t, ctx, db, createTable)
	repo := NewTenantRepository(db)

	var (
		menuID      uint64
		extraMenuID uint64
		userID      uint64
		operator    string
	)
	if err := repo.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		if err := tx.QueryRowContext(ctx,
			`SELECT id FROM sys_menu WHERE code = 'dashboard' ORDER BY id LIMIT 1`).Scan(&menuID); err != nil {
			return fmt.Errorf("dashboard menu: %w", err)
		}
		if err := tx.QueryRowContext(ctx,
			`SELECT id FROM sys_menu WHERE code = 'probe_page' ORDER BY id LIMIT 1`).Scan(&extraMenuID); err != nil {
			return fmt.Errorf("extra menu: %w", err)
		}
		if err := tx.QueryRowContext(ctx,
			`SELECT id, COALESCE(NULLIF(nickname, ''), username, '') FROM sys_user ORDER BY id LIMIT 1`).
			Scan(&userID, &operator); err != nil {
			return fmt.Errorf("probe user: %w", err)
		}
		return nil
	}); err != nil {
		t.Fatalf("probe: %v", err)
	}

	code := fmt.Sprintf("ver_probe_%d", time.Now().UnixNano())
	menus := []uint64{menuID}
	plan, err := repo.CreatePlatformPlan(ctxkey.WithUserID(ctx, userID), PlanWrite{
		Code:         code,
		Name:         "Version Probe",
		Entitlements: []PlanEntitlement{{Key: "quota.seats", Value: "25"}},
		Menus:        &menus,
	})
	if err != nil {
		t.Fatalf("CreatePlatformPlan: %v", err)
	}

	if plan.Version != 1 {
		t.Fatalf("created version = %d, want 1", plan.Version)
	}
	versions, err := repo.ListPlanVersions(ctx, plan.ID)
	if err != nil {
		t.Fatalf("ListPlanVersions after create: %v", err)
	}
	if len(versions) != 1 {
		t.Fatalf("versions after create = %d, want 1", len(versions))
	}
	v1 := versions[0]
	if v1.Version != 1 || v1.Seats != 25 || len(v1.Menus) != 1 || v1.Menus[0] != menuID {
		t.Fatalf("v1 snapshot = %+v", v1)
	}
	if v1.Operator != operator {
		t.Fatalf("v1 operator = %q, want %q", v1.Operator, operator)
	}

	updated, changed, err := repo.UpdatePlatformPlan(ctxkey.WithUserID(ctx, userID), plan.ID, PlanWrite{
		Code:                code,
		Name:                "Version Probe",
		ReplaceEntitlements: true,
		Entitlements:        []PlanEntitlement{{Key: "quota.seats", Value: "50"}},
	})
	if err != nil {
		t.Fatalf("UpdatePlatformPlan: %v", err)
	}
	if !changed {
		t.Fatal("entitlement edit reported no change")
	}
	if updated.Version != 2 {
		t.Fatalf("updated version = %d, want 2", updated.Version)
	}

	versions, err = repo.ListPlanVersions(ctx, plan.ID)
	if err != nil {
		t.Fatalf("ListPlanVersions after update: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("versions after update = %d, want 2", len(versions))
	}
	if versions[0].Version != 2 || versions[0].Seats != 50 ||
		len(versions[0].Menus) != 1 || versions[0].Menus[0] != menuID {
		t.Fatalf("v2 snapshot = %+v", versions[0])
	}
	if versions[1].Version != 1 || versions[1].Seats != 25 {
		t.Fatalf("v1 snapshot drifted = %+v", versions[1])
	}

	// A rename is part of the catalogue: it must bump the version and freeze
	// the new name without touching the menu binding.
	renamed, changed, err := repo.UpdatePlatformPlan(ctxkey.WithUserID(ctx, userID), plan.ID, PlanWrite{
		Code: code,
		Name: "Version Probe Renamed",
	})
	if err != nil {
		t.Fatalf("rename update: %v", err)
	}
	if !changed {
		t.Fatal("rename reported no change")
	}
	if renamed.Version != 3 {
		t.Fatalf("renamed version = %d, want 3", renamed.Version)
	}
	versions, err = repo.ListPlanVersions(ctx, plan.ID)
	if err != nil {
		t.Fatalf("ListPlanVersions after rename: %v", err)
	}
	if len(versions) != 3 || versions[0].Version != 3 || versions[0].Name != "Version Probe Renamed" {
		t.Fatalf("history after rename = %+v", versions)
	}
	if len(versions[0].Menus) != 1 || versions[0].Menus[0] != menuID {
		t.Fatalf("rename snapshot menus = %v", versions[0].Menus)
	}

	// A no-op edit (same code and name, nothing else) must not burn a version.
	untouched, changed, err := repo.UpdatePlatformPlan(ctxkey.WithUserID(ctx, userID), plan.ID, PlanWrite{
		Code: code,
		Name: "Version Probe Renamed",
	})
	if err != nil {
		t.Fatalf("no-op update: %v", err)
	}
	if changed {
		t.Fatal("no-op edit reported a change")
	}
	if untouched.Version != 3 {
		t.Fatalf("no-op version = %d, want 3", untouched.Version)
	}

	// The console submits every field on save: re-sending identical
	// entitlements and menus must not create a snapshot. A remark-only change
	// is stored without bumping the catalogue version either.
	remark := "Probe remark"
	fullSave, changed, err := repo.UpdatePlatformPlan(ctxkey.WithUserID(ctx, userID), plan.ID, PlanWrite{
		Code:                code,
		Name:                "Version Probe Renamed",
		Remark:              &remark,
		ReplaceEntitlements: true,
		Entitlements:        []PlanEntitlement{{Key: "quota.seats", Value: "50"}},
		Menus:               &menus,
	})
	if err != nil {
		t.Fatalf("remark-only full save: %v", err)
	}
	if !changed {
		t.Fatal("remark-only full save reported no change")
	}
	if fullSave.Version != 3 || fullSave.Remark != remark || fullSave.Seats != 50 {
		t.Fatalf("remark-only full save = %+v, want version 3 with new remark", fullSave)
	}
	untouchedFull, changed, err := repo.UpdatePlatformPlan(ctxkey.WithUserID(ctx, userID), plan.ID, PlanWrite{
		Code:                code,
		Name:                "Version Probe Renamed",
		Remark:              &remark,
		ReplaceEntitlements: true,
		Entitlements:        []PlanEntitlement{{Key: "quota.seats", Value: "50"}},
		Menus:               &menus,
	})
	if err != nil {
		t.Fatalf("full no-op save: %v", err)
	}
	if changed {
		t.Fatal("full no-op save reported a change")
	}
	if untouchedFull.Version != 3 {
		t.Fatalf("full no-op version = %d, want 3", untouchedFull.Version)
	}
	versions, err = repo.ListPlanVersions(ctx, plan.ID)
	if err != nil {
		t.Fatalf("ListPlanVersions after no-op saves: %v", err)
	}
	if len(versions) != 3 || versions[0].Version != 3 {
		t.Fatalf("history after no-op saves = %+v, want 3 versions", versions)
	}

	// A real menu binding change must still advance the version and freeze the
	// new binding in its snapshot.
	moreMenus := []uint64{menuID, extraMenuID}
	bound, changed, err := repo.UpdatePlatformPlan(ctxkey.WithUserID(ctx, userID), plan.ID, PlanWrite{
		Code:                code,
		Name:                "Version Probe Renamed",
		Remark:              &remark,
		ReplaceEntitlements: true,
		Entitlements:        []PlanEntitlement{{Key: "quota.seats", Value: "50"}},
		Menus:               &moreMenus,
	})
	if err != nil {
		t.Fatalf("menu binding update: %v", err)
	}
	if !changed {
		t.Fatal("menu binding change reported no change")
	}
	if bound.Version != 4 {
		t.Fatalf("menu binding version = %d, want 4", bound.Version)
	}
	versions, err = repo.ListPlanVersions(ctx, plan.ID)
	if err != nil {
		t.Fatalf("ListPlanVersions after menu change: %v", err)
	}
	if len(versions) != 4 || len(versions[0].Menus) != 2 || versions[0].Menus[1] != extraMenuID {
		t.Fatalf("history after menu change = %+v", versions)
	}

	if _, err := repo.ListPlanVersions(ctx, plan.ID+1_000_000); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing plan err = %v, want ErrNotFound", err)
	}
}

// TestUpdatePlatformPlanNoOpDoesNotBumpVersion covers the console's full-form
// save: when the submitted catalogue matches the stored one, no sys_plan
// update, version bump or propagation query is issued.
func TestUpdatePlatformPlanNoOpDoesNotBumpVersion(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	createdAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	menuRows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"menu_id"}).AddRow(uint64(12))
	}
	// loadPlatformPlan reads the plan row plus its menu binding.
	mock.ExpectQuery(`FROM sys_plan p`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "code", "name", "remark", "enabled", "sort", "version", "created_at",
			"entitlement_key", "entitlement_value",
		}).AddRow(uint64(7), "pro", "Pro", "", true, 0, 3, createdAt, "quota.seats", "50"))
	mock.ExpectQuery(`SELECT menu_id FROM sys_plan_menu WHERE plan_id = \$1`).
		WithArgs(uint64(7)).WillReturnRows(menuRows())
	// listPlanMenuIDs + validatePlanMenus (no new ids, so no assignability query).
	mock.ExpectQuery(`SELECT menu_id FROM sys_plan_menu WHERE plan_id = \$1`).
		WithArgs(uint64(7)).WillReturnRows(menuRows())
	mock.ExpectQuery(`SELECT id FROM sys_menu`).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(12)))
	mock.ExpectQuery(`WITH RECURSIVE platform_tree`).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	remark := ""
	enabled := true
	sort := 0
	menus := []uint64{12}
	item, changed, err := repo.UpdatePlatformPlan(context.Background(), 7, PlanWrite{
		Code:                "pro",
		Name:                "Pro",
		Remark:              &remark,
		Enabled:             &enabled,
		Sort:                &sort,
		ReplaceEntitlements: true,
		Entitlements:        []PlanEntitlement{{Key: "quota.seats", Value: "50"}},
		Menus:               &menus,
	})
	if err != nil {
		t.Fatalf("UpdatePlatformPlan: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
	if changed {
		t.Fatal("no-op save reported a change")
	}
	if item.Version != 3 || item.Seats != 50 || len(item.Menus) != 1 || item.Menus[0] != 12 {
		t.Fatalf("no-op result = %+v", item)
	}
}

// TestListPlanVersionsBackfillsLegacyPlan covers the lazy seed: a plan with no
// version rows gets one snapshot backfilled from the current catalogue with
// creator 0, and the history is re-read in the same transaction.
func TestListPlanVersionsBackfillsLegacyPlan(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectClose()
	mock.MatchExpectationsInOrder(false)

	createdAt := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	snapshot := []byte(`{"planId":7,"code":"legacy","name":"Legacy","version":1,"entitlements":{"quota.seats":"25"},"menus":[9]}`)

	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).
		WithArgs("0").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).
		WithArgs("true").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT 1 FROM sys_plan WHERE id = \$1`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"?column?"}).AddRow(1))
	// First scan: no version rows yet.
	mock.ExpectQuery(`FROM sys_plan_version v`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "version", "snapshot", "created_at", "operator"}))
	// Backfill: planSnapshotForWithActor reads the plan, its entitlements and
	// menu binding, then inserts the missing version row with creator 0.
	mock.ExpectQuery(`SELECT code, name, version FROM sys_plan WHERE id = \$1`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"code", "name", "version"}).AddRow("legacy", "Legacy", 1))
	mock.ExpectQuery(`FROM sys_plan_entitlement`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"entitlement_key", "entitlement_value"}).
			AddRow("quota.seats", "25"))
	mock.ExpectQuery(`FROM sys_plan_menu`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"menu_id"}).AddRow(uint64(9)))
	mock.ExpectQuery(`INSERT INTO sys_plan_version`).
		WithArgs(uint64(7), 1, sqlmock.AnyArg(), uint64(0)).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(uint64(55)))
	// Re-scan: the backfilled row is returned.
	mock.ExpectQuery(`FROM sys_plan_version v`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "version", "snapshot", "created_at", "operator"}).
			AddRow(uint64(55), 1, snapshot, createdAt, ""))
	mock.ExpectCommit()

	repo := NewTenantRepository(&DB{DB: db})
	items, err := repo.ListPlanVersions(context.Background(), 7)
	if err != nil {
		t.Fatalf("ListPlanVersions: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("len = %d, want 1", len(items))
	}
	item := items[0]
	if item.ID != 55 || item.Version != 1 || item.Code != "legacy" || item.Name != "Legacy" {
		t.Fatalf("backfilled row = %+v", item)
	}
	if item.Operator != "" {
		t.Fatalf("backfill operator = %q, want empty", item.Operator)
	}
	if item.Seats != 25 || len(item.Menus) != 1 || item.Menus[0] != 9 {
		t.Fatalf("backfill snapshot = %+v", item)
	}
}

// dsnWithSearchPath pins every connection opened from dsn to the probe schema,
// preserving any libpq options already present in the DSN.
func dsnWithSearchPath(t *testing.T, dsn, schema string) string {
	t.Helper()
	option := "-csearch_path=" + schema
	if u, err := url.Parse(dsn); err == nil && u.Scheme != "" {
		q := u.Query()
		q.Set("options", strings.TrimSpace(q.Get("options")+" "+option))
		u.RawQuery = q.Encode()
		return u.String()
	}
	return strings.TrimSpace(dsn) + " options='" + option + "'"
}

// preparePlanVersionProbe builds the minimal catalogue the plan version flow
// reads (plan, entitlements, menu binding, versions, and the tenant tables the
// propagation step touches), and seeds one dashboard menu and one operator.
// The tables live in the test's dedicated schema (or in pg_temp when the role
// cannot create schemas), so no migrated public schema is required.
func preparePlanVersionProbe(t *testing.T, ctx context.Context, db *DB, createTable string) {
	t.Helper()
	for _, statement := range []string{
		createTable + `sys_menu (
		   id BIGSERIAL PRIMARY KEY,
		   parent_id BIGINT NOT NULL DEFAULT 0,
		   type VARCHAR(16) NOT NULL,
		   name VARCHAR(128) NOT NULL,
		   code VARCHAR(128) NOT NULL,
		   plugin_id VARCHAR(16) NOT NULL DEFAULT '',
		   enabled BOOLEAN NOT NULL DEFAULT TRUE,
		   deleted_at TIMESTAMPTZ NULL
		 )`,
		createTable + `sys_plugin (
		   plugin_id VARCHAR(16) PRIMARY KEY,
		   enabled BOOLEAN NOT NULL DEFAULT TRUE
		 )`,
		createTable + `sys_user (
		   id BIGSERIAL PRIMARY KEY,
		   username VARCHAR(64) NOT NULL,
		   nickname VARCHAR(128) NOT NULL DEFAULT ''
		 )`,
		createTable + `sys_plan (
		   id BIGSERIAL PRIMARY KEY,
		   code VARCHAR(64) NOT NULL,
		   name VARCHAR(128) NOT NULL,
		   remark VARCHAR(500) NOT NULL DEFAULT '',
		   enabled BOOLEAN NOT NULL DEFAULT TRUE,
		   sort INT NOT NULL DEFAULT 0,
		   version INT NOT NULL DEFAULT 1,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   created_by BIGINT NOT NULL DEFAULT 0,
		   updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   updated_by BIGINT NOT NULL DEFAULT 0,
		   UNIQUE (code)
		 )`,
		createTable + `sys_plan_version (
		   id BIGSERIAL PRIMARY KEY,
		   plan_id BIGINT NOT NULL,
		   version INT NOT NULL,
		   snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
		   created_by BIGINT NOT NULL DEFAULT 0,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   UNIQUE (plan_id, version)
		 )`,
		createTable + `sys_plan_entitlement (
		   id BIGSERIAL PRIMARY KEY,
		   plan_id BIGINT NOT NULL,
		   entitlement_key VARCHAR(128) NOT NULL,
		   entitlement_value TEXT NOT NULL DEFAULT '',
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   created_by BIGINT NOT NULL DEFAULT 0,
		   updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   updated_by BIGINT NOT NULL DEFAULT 0,
		   UNIQUE (plan_id, entitlement_key)
		 )`,
		createTable + `sys_plan_menu (
		   plan_id BIGINT NOT NULL,
		   menu_id BIGINT NOT NULL,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   created_by BIGINT NOT NULL DEFAULT 0,
		   PRIMARY KEY (plan_id, menu_id)
		 )`,
		createTable + `sys_tenant_subscription (
		   id BIGSERIAL PRIMARY KEY,
		   tenant_id BIGINT NOT NULL,
		   plan_id BIGINT NOT NULL,
		   status VARCHAR(32) NOT NULL DEFAULT 'active'
		 )`,
		createTable + `sys_tenant_quota (
		   tenant_id BIGINT NOT NULL,
		   quota_key VARCHAR(128) NOT NULL,
		   limit_value BIGINT NOT NULL,
		   used_value BIGINT NOT NULL DEFAULT 0,
		   updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   updated_by BIGINT NOT NULL DEFAULT 0,
		   PRIMARY KEY (tenant_id, quota_key)
		 )`,
		createTable + `sys_role (
		   id BIGSERIAL PRIMARY KEY,
		   tenant_id BIGINT NOT NULL,
		   code VARCHAR(64) NOT NULL,
		   deleted_at TIMESTAMPTZ NULL
		 )`,
		createTable + `sys_role_menu (
		   tenant_id BIGINT NOT NULL DEFAULT 0,
		   role_id BIGINT NOT NULL,
		   menu_id BIGINT NOT NULL,
		   PRIMARY KEY (role_id, menu_id)
		 )`,
		`INSERT INTO sys_menu (parent_id, type, name, code) VALUES (0, 'page', 'Dashboard', 'dashboard')`,
		`INSERT INTO sys_menu (parent_id, type, name, code) VALUES (0, 'page', 'Probe Page', 'probe_page')`,
		`INSERT INTO sys_user (username, nickname) VALUES ('probe', '')`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("prepare plan version probe: %v\nstatement: %s", err, statement)
		}
	}
}
