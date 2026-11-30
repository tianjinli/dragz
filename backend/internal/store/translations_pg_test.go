package store

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// TestTranslationDeletesReportWhatTheyRemoved runs the real DELETE statements
// against a real server.
//
// The delete endpoint addresses a translation by code, and the page shows
// one row per preset entity — so a code that no longer has a record is the normal
// case after another operator clears it. The handler decides 200 or 404 on the
// row count, which only the real statement can produce; a fake would happily
// report a deletion that never happened.
//
// It is skipped unless DRAGZ_VERIFY_DSN points at a disposable database, so a
// normal `go test ./...` stays hermetic:
//
//	docker run -d --rm --name dragz-verify-pg \
//	  -e POSTGRES_USER=verify -e POSTGRES_PASSWORD=verify -e POSTGRES_DB=verify \
//	  -p 25433:5432 postgres:16-alpine
//	DRAGZ_VERIFY_DSN='postgres://verify:verify@127.0.0.1:25433/verify?sslmode=disable' \
//	  go test ./internal/store -run TestTranslationDeletesReportWhatTheyRemoved -v
func TestTranslationDeletesReportWhatTheyRemoved(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the real-database translation test")
	}

	db, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Only the columns the two statements touch; migrations/001_system_init.sql
	// is deliberately not required here.
	schema := []string{
		`DROP TABLE IF EXISTS sys_translation`,
		`CREATE TABLE sys_translation (
		   id BIGSERIAL PRIMARY KEY,
		   code VARCHAR(128) NOT NULL,
		   lang VARCHAR(16) NOT NULL,
		   value TEXT NOT NULL,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   created_by BIGINT NOT NULL DEFAULT 0,
		   updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   updated_by BIGINT NOT NULL DEFAULT 0,
		   UNIQUE (code, lang)
		 )`,
		`DROP TABLE IF EXISTS sys_translation_hidden_code`,
		`CREATE TABLE sys_translation_hidden_code (
		   code VARCHAR(128) PRIMARY KEY,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		 )`,
	}
	for _, stmt := range schema {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}

	repo := NewAuthRepository(db)
	if err := repo.CreateTranslation(ctx, "menu.dashboard", "en", "Workbench"); err != nil {
		t.Fatalf("create: %v", err)
	}

	// First delete removes the row, second one finds nothing left. The page
	// turns the second answer into 404 instead of pretending it deleted a row.
	removed, err := repo.DeleteTranslationForEntity(ctx, "menu.dashboard", "en")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if !removed {
		t.Fatal("first delete reported no removal, want true")
	}
	removed, err = repo.DeleteTranslationForEntity(ctx, "menu.dashboard", "en")
	if err != nil {
		t.Fatalf("second delete: %v", err)
	}
	if removed {
		t.Fatal("second delete reported a removal, want false")
	}

	// The management page deletes an entity row, not one language cell: every
	// language filed under the code must go in one statement, and deleting an
	// entity with nothing left is a successful no-op (the icon stays enabled).
	// The code is also hidden so the row disappears from the list.
	if err := repo.CreateTranslation(ctx, "menu.dashboard", "en", "Dashboard"); err != nil {
		t.Fatalf("create en: %v", err)
	}
	if err := repo.CreateTranslation(ctx, "menu.dashboard", "ja", "ダッシュボード"); err != nil {
		t.Fatalf("create ja: %v", err)
	}
	// Chinese locales and a copy that kept the locale in the code must go with
	// the same delete. Leaving them is what kept the Chinese side of a row.
	for _, lang := range []string{"zh", "zh-CN", "zhCN"} {
		if err := repo.CreateTranslation(ctx, "menu.dashboard", lang, "工作台"); err != nil {
			t.Fatalf("create %s: %v", lang, err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO sys_translation (code, lang, value) VALUES ('menu.dashboard.zhCN', 'zh', '工作台')`); err != nil {
		t.Fatalf("create suffixed chinese: %v", err)
	}
	if removedAll, err := repo.DeleteAndHideTranslationsForEntity(ctx, "menu.dashboard"); err != nil {
		t.Fatalf("delete all: %v", err)
	} else if removedAll != 6 {
		t.Fatalf("delete all removed %d rows, want 6", removedAll)
	}
	var hidden int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sys_translation_hidden_code WHERE code = 'menu.dashboard'`).Scan(&hidden); err != nil {
		t.Fatalf("select hidden: %v", err)
	}
	if hidden != 1 {
		t.Fatalf("hidden rows = %d, want 1", hidden)
	}
	if removedAll, err := repo.DeleteAndHideTranslationsForEntity(ctx, "menu.dashboard"); err != nil {
		t.Fatalf("second delete all: %v", err)
	} else if removedAll != 0 {
		t.Fatalf("second delete all removed %d rows, want 0", removedAll)
	}

	// Saving the same code again is the restore path: it un-hides the row as
	// part of the insert, so the list brings it back exactly once.
	if err := repo.CreateTranslation(ctx, "menu.dashboard", "en", "Dashboard"); err != nil {
		t.Fatalf("restore create: %v", err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sys_translation_hidden_code WHERE code = 'menu.dashboard'`).Scan(&hidden); err != nil {
		t.Fatalf("select hidden after restore: %v", err)
	}
	if hidden != 0 {
		t.Fatalf("hidden rows after restore = %d, want 0", hidden)
	}

	// The same statement is used to clear a language on save, where "nothing to
	// delete" must stay a success: an entity with no text in this language is a
	// normal state, not an error.
	if err := repo.CreateTranslation(ctx, "menu.files", "en", "Files"); err != nil {
		t.Fatalf("create: %v", err)
	}
	var id int64
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM sys_translation WHERE code = 'menu.files' AND lang = 'en'`).Scan(&id); err != nil {
		t.Fatalf("select id: %v", err)
	}
	if err := repo.UpdateTranslation(ctx, id, "en", ""); err != nil {
		t.Fatalf("clear existing: %v", err)
	}
	// Clearing again must say the record is gone rather than answer ok: an edit
	// addressed by a record id has nothing left to write.
	if err := repo.UpdateTranslation(ctx, id, "en", ""); !errors.Is(err, ErrTranslationNotFound) {
		t.Fatalf("clear missing = %v, want ErrTranslationNotFound", err)
	}
}

// TestListEntityTranslationsFiltersByNamespace covers the list page's group
// filter: a namespace keeps only matching code prefixes and the window
// total reflects that filter, not the unfiltered catalog.
//
// Skipped unless DRAGZ_VERIFY_DSN is set — same disposable-database rule as
// TestTranslationDeletesReportWhatTheyRemoved.
func TestListEntityTranslationsFiltersByNamespace(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the real-database translation test")
	}

	db, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	schema := []string{
		`DROP VIEW IF EXISTS v_preset_entity`,
		`DROP TABLE IF EXISTS sys_translation`,
		`CREATE TABLE sys_translation (
		   id BIGSERIAL PRIMARY KEY,
		   code VARCHAR(128) NOT NULL,
		   lang VARCHAR(16) NOT NULL,
		   value TEXT NOT NULL,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   created_by BIGINT NOT NULL DEFAULT 0,
		   updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   updated_by BIGINT NOT NULL DEFAULT 0,
		   UNIQUE (code, lang)
		 )`,
		`DROP TABLE IF EXISTS sys_translation_hidden_code`,
		`CREATE TABLE sys_translation_hidden_code (
		   code VARCHAR(128) PRIMARY KEY,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		 )`,
		`CREATE VIEW v_preset_entity AS
		   SELECT * FROM (VALUES
		     ('menu.dashboard'::text, '工作台'::text, NOW()),
		     ('menu.system', '系统管理', NOW()),
		     ('dict.priority', '优先级', NOW()),
		     ('dict.user_sex.male', '男', NOW())
		   ) AS t(code, source, updated_at)`,
	}
	for _, stmt := range schema {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}

	repo := NewAuthRepository(db)
	if err := repo.CreateTranslation(ctx, "menu.dashboard", "en", "Workbench"); err != nil {
		t.Fatalf("create: %v", err)
	}

	items, total, err := repo.ListEntityTranslations(ctx, "en", "all", "", "menu", 1, 20)
	if err != nil {
		t.Fatalf("list menu: %v", err)
	}
	if total != 2 {
		t.Fatalf("menu total = %d, want 2", total)
	}
	if len(items) != 2 {
		t.Fatalf("menu items = %d, want 2", len(items))
	}
	for _, item := range items {
		if len(item.Code) < 5 || item.Code[:5] != "menu." {
			t.Fatalf("unexpected code %q under menu filter", item.Code)
		}
	}
	if items[0].Value != "Workbench" {
		t.Fatalf("dashboard value = %q, want Workbench", items[0].Value)
	}
	if items[1].Value != "" {
		t.Fatalf("system value = %q, want empty", items[1].Value)
	}

	items, total, err = repo.ListEntityTranslations(ctx, "en", "all", "", "dict", 1, 20)
	if err != nil {
		t.Fatalf("list dict: %v", err)
	}
	if total != 2 || len(items) != 2 {
		t.Fatalf("dict filter = total %d items %+v, want the type and its item", total, items)
	}
	if items[0].Code != "dict.priority" || items[0].Value != "" {
		t.Fatalf("dict type row = %+v, want untranslated dict.priority", items[0])
	}
	if items[1].Code != "dict.user_sex.male" {
		t.Fatalf("dict item row = %+v, want dict.user_sex.male", items[1])
	}

	_, total, err = repo.ListEntityTranslations(ctx, "en", "all", "", "", 1, 20)
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if total != 4 {
		t.Fatalf("all total = %d, want 4", total)
	}

	// A deleted code disappears from both the page and its window total,
	// while the preset entity that owns the source text stays in the catalog.
	if _, err := db.ExecContext(ctx,
		`INSERT INTO sys_translation_hidden_code (code) VALUES ('menu.system')`); err != nil {
		t.Fatalf("hide code: %v", err)
	}
	items, total, err = repo.ListEntityTranslations(ctx, "en", "all", "", "menu", 1, 20)
	if err != nil {
		t.Fatalf("list menu after hide: %v", err)
	}
	if total != 1 || len(items) != 1 || items[0].Code != "menu.dashboard" {
		t.Fatalf("menu after hide = total %d items %+v, want only dashboard", total, items)
	}
	// The hidden code is still offered for re-adding, but without its old
	// Chinese text: a fresh add must not inherit the pre-delete wording.
	candidates, err := repo.UntranslatedEntities(ctx, "en", "menu.system")
	if err != nil {
		t.Fatalf("candidates after hide: %v", err)
	}
	if len(candidates) != 1 || candidates[0].Code != "menu.system" || candidates[0].Source != "" {
		t.Fatalf("candidates after hide = %+v, want one menu.system with empty source", candidates)
	}
	var preset int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM v_preset_entity WHERE code = 'menu.system'`).Scan(&preset); err != nil {
		t.Fatalf("select preset: %v", err)
	}
	if preset != 1 {
		t.Fatalf("preset entity was removed, count = %d", preset)
	}
}

// TestSeedTranslationSkipsDeletedCodes keeps a compiled-in default from
// resurrecting a translation the operator deleted.
//
// Deleting a row writes a tombstone and removes every translation of that code,
// so the list hides it. The seed path inserts with ON CONFLICT DO NOTHING and
// would happily add the row back on the next boot, leaving a translation that
// exists in the table but never appears on the page (the dictionary item whose
// Chinese is still there yet has no row in the list). The seed must respect the
// tombstone; only an explicit save may restore the code.
//
// Skipped unless DRAGZ_VERIFY_DSN is set — same disposable-database rule as
// TestTranslationDeletesReportWhatTheyRemoved.
func TestSeedTranslationSkipsDeletedCodes(t *testing.T) {
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping the real-database translation test")
	}

	db, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for _, stmt := range []string{
		`DROP TABLE IF EXISTS sys_translation`,
		`CREATE TABLE sys_translation (
		   id BIGSERIAL PRIMARY KEY,
		   code VARCHAR(128) NOT NULL,
		   lang VARCHAR(16) NOT NULL,
		   value TEXT NOT NULL,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   created_by BIGINT NOT NULL DEFAULT 0,
		   updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		   updated_by BIGINT NOT NULL DEFAULT 0,
		   UNIQUE (code, lang)
		 )`,
		`DROP TABLE IF EXISTS sys_translation_hidden_code`,
		`CREATE TABLE sys_translation_hidden_code (
		   code VARCHAR(128) PRIMARY KEY,
		   created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		 )`,
		`INSERT INTO sys_translation_hidden_code (code) VALUES ('dict.user_sex.unknown')`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("schema: %v", err)
		}
	}

	repo := NewAuthRepository(db)
	if err := repo.queries.UpsertTranslationIfAbsent(ctx, sqlcstore.UpsertTranslationIfAbsentParams{
		Code: "dict.user_sex.unknown", Lang: "en", Value: "Unknown",
	}); err != nil {
		t.Fatalf("seed insert: %v", err)
	}
	var seeded int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sys_translation WHERE code = 'dict.user_sex.unknown'`).Scan(&seeded); err != nil {
		t.Fatalf("count seeded: %v", err)
	}
	if seeded != 0 {
		t.Fatalf("seed wrote %d rows for a deleted code, want 0", seeded)
	}

	// A code that was never deleted still gets its seeded default.
	if err := repo.queries.UpsertTranslationIfAbsent(ctx, sqlcstore.UpsertTranslationIfAbsentParams{
		Code: "dict.user_sex.male", Lang: "en", Value: "Male",
	}); err != nil {
		t.Fatalf("seed insert: %v", err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sys_translation WHERE code = 'dict.user_sex.male'`).Scan(&seeded); err != nil {
		t.Fatalf("count seeded: %v", err)
	}
	if seeded != 1 {
		t.Fatalf("seed wrote %d rows for a live code, want 1", seeded)
	}
}
