package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dragz-admin/backend/internal/auditlog"

	"github.com/lib/pq"
)

func TestOptionsValidate(t *testing.T) {
	base := options{dsn: "postgres://localhost/test", sourceSchema: "public", backupSchema: "audit_backfill", batchSize: 100}
	if err := base.validate(); err != nil {
		t.Fatalf("valid options rejected: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*options)
	}{
		{"empty dsn", func(o *options) { o.dsn = "" }},
		{"bad source schema", func(o *options) { o.sourceSchema = "public;drop" }},
		{"bad backup schema", func(o *options) { o.backupSchema = "Audit_Backfill" }},
		{"bad backup name", func(o *options) { o.backupName = "x-y" }},
		{"batch too small", func(o *options) { o.batchSize = 0 }},
		{"batch too large", func(o *options) { o.batchSize = 100001 }},
		{"add-check without apply", func(o *options) { o.addCheck = true }},
	}
	for _, tc := range cases {
		opts := base
		tc.mutate(&opts)
		if err := opts.validate(); err == nil {
			t.Errorf("%s: expected validation error", tc.name)
		}
	}
}

func TestLiteralList(t *testing.T) {
	if got := literalList([]string{"system.user", "a'b"}); got != "'system.user', 'a''b'" {
		t.Fatalf("literalList = %s", got)
	}
}

// TestCheckCatalogueMatchesCode guards against drift between the Go catalogue
// and the frozen CHECK lists in migration 010 plus the catalogue table seeded
// by migration 012 (which replaced the static CHECKs with function-backed ones).
func TestCheckCatalogueMatchesCode(t *testing.T) {
	moduleList, actionList := catalogueStrings(auditlog.Modules()),
		catalogueStrings(auditlog.Actions())
	path010 := filepath.Join("..", "..", "migrations", "010_operation_log_module_check.sql")
	body010, err := os.ReadFile(path010)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		marker string
		codes  []string
	}{
		{"CHECK (module IN (\n", moduleList},
		{"CHECK (action IN (\n", actionList},
	} {
		start := strings.Index(string(body010), want.marker)
		if start < 0 {
			t.Fatalf("%s: missing %q", path010, want.marker)
		}
		rest := string(body010)[start+len(want.marker):]
		end := strings.Index(rest, "))")
		if end < 0 {
			t.Fatalf("%s: unterminated CHECK list", path010)
		}
		var got []string
		for _, item := range strings.Split(rest[:end], ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			got = append(got, strings.Trim(item, "'"))
		}
		if strings.Join(got, "|") != strings.Join(want.codes, "|") {
			t.Fatalf("%s: CHECK list drifted from internal/auditlog:\ngot:  %v\nwant: %v", path010, got, want.codes)
		}
	}

	path012 := filepath.Join("..", "..", "migrations", "012_plugin_audit_catalog.sql")
	body012, err := os.ReadFile(path012)
	if err != nil {
		t.Fatal(err)
	}
	seedStart := strings.Index(string(body012), "VALUES\n")
	if seedStart < 0 {
		t.Fatalf("%s: missing catalogue seed VALUES", path012)
	}
	seedEnd := strings.Index(string(body012)[seedStart:], "ON CONFLICT")
	if seedEnd < 0 {
		t.Fatalf("%s: unterminated catalogue seed", path012)
	}
	seed := string(body012)[seedStart : seedStart+seedEnd]
	seedModules, seedActions := []string{}, []string{}
	for _, line := range strings.Split(seed, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "('module', ") && !strings.HasPrefix(line, "('action', ") {
			continue
		}
		parts := strings.Split(line, ",")
		kind := strings.Trim(parts[0], "(' ")
		code := strings.Trim(parts[1], " '")
		if kind == "module" {
			seedModules = append(seedModules, code)
		} else {
			seedActions = append(seedActions, code)
		}
	}
	if strings.Join(seedModules, "|") != strings.Join(moduleList, "|") ||
		strings.Join(seedActions, "|") != strings.Join(actionList, "|") {
		t.Fatalf("%s: catalogue seed drifted from internal/auditlog:\nmodules: %v\nwant:    %v\nactions: %v\nwant:    %v",
			path012, seedModules, moduleList, seedActions, actionList)
	}
}

// TestBackfillAgainstPostgres runs the full dry-run, backup, backfill and CHECK
// flow against a disposable schema. Skipped unless DRAGZ_VERIFY_DSN is set.
func TestBackfillAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the audit backfill integration test")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	source := fmt.Sprintf("audit_bf_src_%d", time.Now().UnixNano())
	backup := source + "_bak"
	t.Cleanup(func() {
		// Cleanup runs after defers, so close the pool here instead of via defer.
		defer func() { _ = db.Close() }()
		for _, schema := range []string{backup, source} {
			if _, err := db.ExecContext(ctx,
				`DROP SCHEMA IF EXISTS `+pq.QuoteIdentifier(schema)+` CASCADE`,
			); err != nil {
				t.Errorf("drop probe schema %s: %v", schema, err)
			}
		}
	})
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE SCHEMA `+pq.QuoteIdentifier(source)); err != nil {
		t.Fatal(err)
	}
	sourceTable := pq.QuoteIdentifier(source) + ".sys_operation_log"
	if _, err := db.ExecContext(ctx, `CREATE TABLE `+sourceTable+` (
		id BIGSERIAL PRIMARY KEY,
		tenant_id BIGINT NOT NULL DEFAULT 1,
		module VARCHAR(64) NOT NULL,
		action VARCHAR(64) NOT NULL,
		permission VARCHAR(128) NOT NULL DEFAULT ''
	)`); err != nil {
		t.Fatal(err)
	}
	seed := []struct{ module, action, permission string }{
		{"system", "create_or_execute", "system:user:create"},
		{"system.mail-template", "reset-password", "system:mail-template:reset-password"},
		{"", "create_or_execute", "system:role:manage"},
		{"system", "create", ""}, // unresolved: no permission to derive a module
		{"system.user", "update", "system:user:update"},
		{"system.mail-template", "create", "system:mail-template:create"}, // module-only change
	}
	for _, row := range seed {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO `+sourceTable+` (module, action, permission) VALUES ($1, $2, $3)`,
			row.module, row.action, row.permission,
		); err != nil {
			t.Fatal(err)
		}
	}

	opts := options{
		dsn: dsn, sourceSchema: source, backupSchema: backup,
		backupName: "probe_backup", batchSize: 2,
	}
	got, err := run(ctx, db, opts)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if got.Mode != "dry-run" || got.Total != 6 || got.RowsChanged != 4 || got.Unresolved != 1 {
		t.Fatalf("unexpected dry-run report: %+v", got)
	}
	if _, err := db.ExecContext(ctx, `SELECT 1 FROM `+pq.QuoteIdentifier(backup)+`.probe_backup`); err == nil {
		t.Fatal("dry-run must not create a backup table")
	}

	// Unresolved rows block CHECK enforcement and roll back the whole tx.
	blocked := opts
	blocked.apply, blocked.addCheck = true, true
	if _, err := run(ctx, db, blocked); err == nil || !strings.Contains(err.Error(), "unresolved rows") {
		t.Fatalf("expected unresolved rows to block -add-check, got %v", err)
	}
	if _, err := db.ExecContext(ctx, `SELECT 1 FROM `+pq.QuoteIdentifier(backup)+`.probe_backup`); err == nil {
		t.Fatal("failed apply must roll back the backup table")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM `+sourceTable+` WHERE permission = ''`); err != nil {
		t.Fatal(err)
	}

	applied, err := run(ctx, db, blocked)
	if err != nil {
		diagnose, _ := db.QueryContext(ctx, `SELECT id, module, action, permission FROM `+sourceTable+` ORDER BY id`)
		if diagnose != nil {
			for diagnose.Next() {
				var id int64
				var m, a, p string
				_ = diagnose.Scan(&id, &m, &a, &p)
				t.Logf("row %d: module=%q action=%q permission=%q", id, m, a, p)
			}
			_ = diagnose.Close()
		}
		t.Fatalf("apply: %v", err)
	}
	if applied.Mode != "apply" || applied.Total != 5 || applied.RowsChanged != 4 || applied.Unresolved != 0 {
		t.Fatalf("unexpected apply report: %+v", applied)
	}
	if len(applied.ChecksAdded) != 2 {
		t.Fatalf("expected 2 CHECK constraints, got %v", applied.ChecksAdded)
	}

	want := []struct{ module, action string }{
		{"system.user", "create"},
		{"system.mail_template", "reset_password"},
		{"system.role", "execute"},
		{"system.user", "update"},
		{"system.mail_template", "create"},
	}
	rows, err := db.QueryContext(ctx, `SELECT module, action FROM `+sourceTable+` ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for i := 0; rows.Next(); i++ {
		var module, action string
		if err := rows.Scan(&module, &action); err != nil {
			t.Fatal(err)
		}
		if i >= len(want) || module != want[i].module || action != want[i].action {
			t.Fatalf("row %d = (%q, %q), want %+v", i, module, action, want)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	var backupCount, originalSystem, originalHyphen int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*),
		        COUNT(*) FILTER (WHERE module = 'system'),
		        COUNT(*) FILTER (WHERE module = 'system.mail-template')
		 FROM `+pq.QuoteIdentifier(backup)+`.probe_backup`,
	).Scan(&backupCount, &originalSystem, &originalHyphen); err != nil {
		t.Fatal(err)
	}
	if backupCount != 5 || originalSystem != 1 || originalHyphen != 2 {
		t.Fatalf("backup mismatch: count=%d original_system=%d original_hyphen=%d",
			backupCount, originalSystem, originalHyphen)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO `+sourceTable+` (module, action) VALUES ('system', 'create')`,
	); err == nil {
		t.Fatal("CHECK constraint must reject the removed generic system module")
	}

	// Rerunning is a no-op and does not re-add existing constraints.
	again, err := run(ctx, db, blocked)
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if again.RowsChanged != 0 || len(again.ChecksAdded) != 0 {
		t.Fatalf("rerun is not idempotent: %+v", again)
	}
	if again.BackupTable != pq.QuoteIdentifier(backup)+"."+pq.QuoteIdentifier("probe_backup_1") {
		t.Fatalf("rerun should create a fresh suffixed backup, got %s", again.BackupTable)
	}
}
