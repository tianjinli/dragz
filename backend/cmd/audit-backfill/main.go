// Command audit-backfill repairs historical sys_operation_log rows so that
// every module and action belongs to the closed catalogue in
// internal/auditlog. It is the P2 follow-up to removing the generic "system"
// fallback: read-time normalization stays for safety, but stored rows can be
// brought in line with the strict contract before the CHECK constraints are
// enforced.
//
// The transformation is derived from auditlog.ResolveStored, the same source
// of truth used by the Go writers and the SQL operation-log filters.
//
// Safety model:
//   - Dry-run by default; -apply is required to write anything.
//   - -apply runs one REPEATABLE READ transaction: full backup first, then
//     bounded keyset-paged updates, then optional CHECK constraints. Any
//     failure rolls everything back, including the backup table.
//   - Rows that cannot be mapped into the catalogue are never invented a
//     generic code. They are reported for manual classification and block
//     -add-check.
//
// Usage:
//
//	go run ./cmd/audit-backfill -dsn 'postgres://...'                  # report only
//	go run ./cmd/audit-backfill -dsn 'postgres://...' -apply -add-check
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"dragz-admin/backend/internal/auditlog"

	"github.com/lib/pq"
)

const (
	defaultBackupSchema = "audit_backfill"
	moduleCheckName     = "ck_sys_operation_log_module_catalog"
	actionCheckName     = "ck_sys_operation_log_action_catalog"
	defaultBatchSize    = 5000
	maxUnresolvedSample = 20
)

var identifierPattern = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

type options struct {
	dsn          string
	apply        bool
	addCheck     bool
	sourceSchema string
	backupSchema string
	backupName   string
	json         bool
	batchSize    int
}

type rowUpdate struct {
	id     int64
	module string
	action string
}

type unresolvedRow struct {
	ID         int64  `json:"id"`
	Module     string `json:"module"`
	Action     string `json:"action"`
	Permission string `json:"permission"`
}

type report struct {
	Mode              string           `json:"mode"`
	Total             int64            `json:"total"`
	RowsChanged       int64            `json:"rowsChanged"`
	ModuleChanged     int64            `json:"moduleChanged"`
	ActionChanged     int64            `json:"actionChanged"`
	Unresolved        int64            `json:"unresolved"`
	StoredModules     map[string]int64 `json:"storedModules"`
	BackupTable       string           `json:"backupTable,omitempty"`
	ChecksAdded       []string         `json:"checksAdded,omitempty"`
	UnresolvedSamples []unresolvedRow  `json:"unresolvedSamples,omitempty"`
}

type plan struct {
	updates    []rowUpdate
	unresolved int64
	samples    []unresolvedRow
	targets    map[string]int64
	total      int64
}

func main() {
	opts := parseOptions(os.Args[1:], os.Getenv("DRAGZ_MIGRATE_DSN"))
	if err := opts.validate(); err != nil {
		log.Fatalf("invalid options: %v", err)
	}

	db, err := sql.Open("postgres", opts.dsn)
	if err != nil {
		log.Fatalf("open dsn: %v", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		log.Fatalf("ping dsn: %v", err)
	}

	result, err := run(context.Background(), db, opts)
	if err != nil {
		log.Fatalf("audit backfill failed (no changes committed): %v", err)
	}
	if opts.json {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			log.Fatalf("encode report: %v", err)
		}
	} else {
		printReport(result)
	}
}

func parseOptions(args []string, envDSN string) options {
	var opts options
	fs := flag.NewFlagSet("audit-backfill", flag.ExitOnError)
	fs.StringVar(&opts.dsn, "dsn", envDSN, "Postgres DSN (defaults to DRAGZ_MIGRATE_DSN)")
	fs.BoolVar(&opts.apply, "apply", false, "commit the backup and backfill (default: dry-run)")
	fs.BoolVar(&opts.addCheck, "add-check", false, "add catalogue CHECK constraints after backfill (requires -apply and zero unresolved rows)")
	fs.StringVar(&opts.sourceSchema, "source-schema", "public", "schema holding sys_operation_log")
	fs.StringVar(&opts.backupSchema, "backup-schema", defaultBackupSchema, "schema for the pre-backfill table copy")
	fs.StringVar(&opts.backupName, "backup-name", "", "backup table name (default: sys_operation_log_<UTC timestamp>)")
	fs.BoolVar(&opts.json, "json", false, "emit the report as JSON")
	fs.IntVar(&opts.batchSize, "batch-size", defaultBatchSize, "rows per keyset-paged read")
	_ = fs.Parse(args)
	return opts
}

func (o options) validate() error {
	if o.dsn == "" {
		return fmt.Errorf("-dsn or DRAGZ_MIGRATE_DSN is required")
	}
	if !identifierPattern.MatchString(o.sourceSchema) {
		return fmt.Errorf("-source-schema %q must match %s", o.sourceSchema, identifierPattern)
	}
	if !identifierPattern.MatchString(o.backupSchema) {
		return fmt.Errorf("-backup-schema %q must match %s", o.backupSchema, identifierPattern)
	}
	if o.backupName != "" && !identifierPattern.MatchString(o.backupName) {
		return fmt.Errorf("-backup-name %q must match %s", o.backupName, identifierPattern)
	}
	if o.batchSize < 1 || o.batchSize > 100000 {
		return fmt.Errorf("-batch-size must be between 1 and 100000")
	}
	if o.addCheck && !o.apply {
		return fmt.Errorf("-add-check requires -apply")
	}
	return nil
}

func run(ctx context.Context, db *sql.DB, opts options) (*report, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// A backup and a backfill must see one consistent snapshot of the table.
	// app.rls_bypass makes FORCE ROW LEVEL SECURITY visible to the whole audit
	// table even for a non-superuser migration role.
	if _, err := tx.ExecContext(ctx, `SET LOCAL TRANSACTION ISOLATION LEVEL REPEATABLE READ`); err != nil {
		return nil, fmt.Errorf("set isolation level: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `SET LOCAL app.rls_bypass = 'on'`); err != nil {
		return nil, fmt.Errorf("enable rls bypass: %w", err)
	}

	sourceTable := pq.QuoteIdentifier(opts.sourceSchema) + ".sys_operation_log"
	p, err := buildPlan(ctx, tx, sourceTable, opts.batchSize)
	if err != nil {
		return nil, err
	}

	out := &report{
		Mode:              "dry-run",
		Total:             p.total,
		RowsChanged:       int64(len(p.updates)),
		Unresolved:        p.unresolved,
		StoredModules:     p.targets,
		UnresolvedSamples: p.samples,
	}
	for _, u := range p.updates {
		if u.module != "" {
			out.ModuleChanged++
		}
		if u.action != "" {
			out.ActionChanged++
		}
	}

	if opts.apply {
		backupName := opts.backupName
		if backupName == "" {
			backupName = "sys_operation_log_" + time.Now().UTC().Format("20060102_150405")
		}
		backupTable, err := copyBackup(ctx, tx, sourceTable, opts.backupSchema, backupName, p.total)
		if err != nil {
			return nil, err
		}
		out.BackupTable = backupTable
		if err := applyUpdates(ctx, tx, sourceTable, p.updates); err != nil {
			return nil, err
		}
		out.Mode = "apply"

		if opts.addCheck {
			if p.unresolved > 0 {
				return nil, fmt.Errorf("refusing -add-check: %d unresolved rows need manual classification first", p.unresolved)
			}
			checks, err := ensureCheckConstraints(ctx, tx, sourceTable)
			if err != nil {
				return nil, err
			}
			out.ChecksAdded = checks
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	return out, nil
}

// buildPlan reads the whole table in id order and decides the target of each
// row. Only updates that change at least one column are collected, which makes
// rerunning the tool a no-op.
func buildPlan(ctx context.Context, tx *sql.Tx, sourceTable string, batchSize int) (*plan, error) {
	p := &plan{targets: make(map[string]int64)}
	stmt, err := tx.PrepareContext(ctx,
		`SELECT id, module, action, permission FROM `+sourceTable+`
		 WHERE id > $1 ORDER BY id LIMIT $2`)
	if err != nil {
		return nil, fmt.Errorf("prepare scan: %w", err)
	}
	defer stmt.Close()

	var lastID int64
	for {
		rows, err := stmt.QueryContext(ctx, lastID, batchSize)
		if err != nil {
			return nil, fmt.Errorf("scan sys_operation_log: %w", err)
		}
		count := 0
		for rows.Next() {
			var id int64
			var module, action, permission string
			if err := rows.Scan(&id, &module, &action, &permission); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan row: %w", err)
			}
			p.total++
			p.targets[module]++
			lastID = id
			count++

			resolvedModule, resolvedAction, ok := auditlog.ResolveStored(module, action, permission)
			if !ok {
				p.unresolved++
				if len(p.samples) < maxUnresolvedSample {
					p.samples = append(p.samples, unresolvedRow{
						ID: id, Module: module, Action: action, Permission: permission,
					})
				}
				continue
			}
			update := rowUpdate{id: id}
			if string(resolvedModule) != module {
				update.module = string(resolvedModule)
			}
			if string(resolvedAction) != action {
				update.action = string(resolvedAction)
			}
			if update.module != "" || update.action != "" {
				p.updates = append(p.updates, update)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan rows: %w", err)
		}
		if err := rows.Close(); err != nil {
			return nil, fmt.Errorf("close scan: %w", err)
		}
		if count < batchSize {
			break
		}
	}
	return p, nil
}

// copyBackup never overwrites an existing backup: a repeated -backup-name
// gets a numeric suffix so old copies remain available for audit.
func copyBackup(ctx context.Context, tx *sql.Tx, sourceTable, schema, table string, total int64) (string, error) {
	if _, err := tx.ExecContext(ctx,
		`CREATE SCHEMA IF NOT EXISTS `+pq.QuoteIdentifier(schema),
	); err != nil {
		return "", fmt.Errorf("create backup schema: %w", err)
	}
	name := table
	qualified := ""
	for suffix := 1; ; suffix++ {
		qualified = pq.QuoteIdentifier(schema) + "." + pq.QuoteIdentifier(name)
		var exists bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			                WHERE n.nspname = $1 AND c.relname = $2)`,
			schema, name,
		).Scan(&exists); err != nil {
			return "", fmt.Errorf("check backup table %s: %w", qualified, err)
		}
		if !exists {
			break
		}
		name = fmt.Sprintf("%s_%d", table, suffix)
	}
	if _, err := tx.ExecContext(ctx,
		`CREATE TABLE `+qualified+` AS SELECT * FROM `+sourceTable,
	); err != nil {
		return "", fmt.Errorf("create backup table %s: %w", qualified, err)
	}
	var copied int64
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+qualified).Scan(&copied); err != nil {
		return "", fmt.Errorf("verify backup count: %w", err)
	}
	if copied != total {
		return "", fmt.Errorf("backup row count %d does not match source %d", copied, total)
	}
	return qualified, nil
}

// applyUpdates only sets the columns that actually change; passing NULL for
// an unchanged column would violate NOT NULL on sys_operation_log.
func applyUpdates(ctx context.Context, tx *sql.Tx, sourceTable string, updates []rowUpdate) error {
	if len(updates) == 0 {
		return nil
	}
	statements := map[uint8]*sql.Stmt{}
	defer func() {
		for _, stmt := range statements {
			_ = stmt.Close()
		}
	}()
	for _, u := range updates {
		key := uint8(0)
		if u.module != "" {
			key |= 1
		}
		if u.action != "" {
			key |= 2
		}
		if key == 0 {
			continue
		}
		stmt := statements[key]
		if stmt == nil {
			var query string
			switch key {
			case 1:
				query = `UPDATE ` + sourceTable + ` SET module = $1 WHERE id = $2`
			case 2:
				query = `UPDATE ` + sourceTable + ` SET action = $1 WHERE id = $2`
			default:
				query = `UPDATE ` + sourceTable + ` SET module = $1, action = $2 WHERE id = $3`
			}
			var err error
			stmt, err = tx.PrepareContext(ctx, query)
			if err != nil {
				return fmt.Errorf("prepare update: %w", err)
			}
			statements[key] = stmt
		}

		var res sql.Result
		var err error
		switch key {
		case 1:
			res, err = stmt.ExecContext(ctx, u.module, u.id)
		case 2:
			res, err = stmt.ExecContext(ctx, u.action, u.id)
		default:
			res, err = stmt.ExecContext(ctx, u.module, u.action, u.id)
		}
		if err != nil {
			return fmt.Errorf("update row %d: %w", u.id, err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("check update row %d: %w", u.id, err)
		}
		if affected != 1 {
			return fmt.Errorf("update row %d affected %d rows, want 1", u.id, affected)
		}
	}
	return nil
}

// ensureCheckConstraints adds the closed-catalogue constraints generated from
// internal/auditlog, skipping any constraint already in place so reruns stay
// idempotent. The same SQL is shipped in migrations/010.
func ensureCheckConstraints(ctx context.Context, tx *sql.Tx, sourceTable string) ([]string, error) {
	defs := []struct {
		name   string
		column string
		values []string
	}{
		{moduleCheckName, "module", catalogueStrings(auditlog.Modules())},
		{actionCheckName, "action", catalogueStrings(auditlog.Actions())},
	}
	var added []string
	for _, def := range defs {
		var exists bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2)`,
			sourceTable, def.name,
		).Scan(&exists); err != nil {
			return nil, fmt.Errorf("check constraint %s: %w", def.name, err)
		}
		if exists {
			continue
		}
		sql := `ALTER TABLE ` + sourceTable + ` ADD CONSTRAINT ` + pq.QuoteIdentifier(def.name) +
			` CHECK (` + def.column + ` IN (` + literalList(def.values) + `))`
		if _, err := tx.ExecContext(ctx, sql); err != nil {
			return nil, fmt.Errorf("add constraint %s: %w", def.name, err)
		}
		added = append(added, def.name)
	}
	return added, nil
}

func catalogueStrings(entries []auditlog.Entry) []string {
	codes := make([]string, 0, len(entries))
	for _, entry := range entries {
		codes = append(codes, entry.Code)
	}
	return codes
}

func literalList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, value := range values {
		quoted = append(quoted, pq.QuoteLiteral(value))
	}
	return strings.Join(quoted, ", ")
}

func printReport(r *report) {
	fmt.Printf("mode: %s\n", r.Mode)
	fmt.Printf("total rows: %d\n", r.Total)
	fmt.Printf("rows to change: %d (module %d, action %d)\n", r.RowsChanged, r.ModuleChanged, r.ActionChanged)
	fmt.Printf("unresolved rows: %d\n", r.Unresolved)
	if r.BackupTable != "" {
		fmt.Printf("backup: %s\n", r.BackupTable)
	}
	if len(r.ChecksAdded) > 0 {
		fmt.Printf("checks added: %s\n", strings.Join(r.ChecksAdded, ", "))
	}
	fmt.Println("stored modules (catalogue):")
	for _, entry := range auditlog.Modules() {
		if n := r.StoredModules[entry.Code]; n > 0 {
			fmt.Printf("  %-24s %d\n", entry.Code, n)
		}
	}
	type legacyCount struct {
		code string
		n    int64
	}
	var legacy []legacyCount
	for code, n := range r.StoredModules {
		if !auditlog.ValidModule(code) {
			legacy = append(legacy, legacyCount{code, n})
		}
	}
	sort.Slice(legacy, func(i, j int) bool {
		if legacy[i].n != legacy[j].n {
			return legacy[i].n > legacy[j].n
		}
		return legacy[i].code < legacy[j].code
	})
	if len(legacy) > 0 {
		fmt.Println("stored modules (outside catalogue):")
		for _, item := range legacy {
			fmt.Printf("  %-24s %d\n", item.code, item.n)
		}
	}
	fmt.Println("unresolved samples:")
	if len(r.UnresolvedSamples) == 0 {
		fmt.Println("  (none)")
	}
	for _, row := range r.UnresolvedSamples {
		fmt.Printf("  id=%d module=%q action=%q permission=%q\n", row.ID, row.Module, row.Action, row.Permission)
	}
}
