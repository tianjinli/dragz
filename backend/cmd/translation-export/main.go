// Command translation-export is a one-off tool for migration 106: it dumps
// everything sys_translation holds into JSON drafts before the table is
// dropped, so no administrator-edited label is silently lost.
//
// The new design keeps labels at their source of truth:
//
//   - menu / perm / dict English labels move to the frontend language packs
//     (frontend/admin/src/locales/en.json). The tool emits them in the draft
//     shape the frontend consumes:
//
//     {
//       "menu": { "<menu code>": "<en label>" },
//       "perm": { "<perm code>": "<en label>" },
//       "dict": { "<type code>": { "name": "<en>", "items": { "<value>": "<en>" } } }
//     }
//
//   - operation.module.* / operation.action.* are already code-defined in
//     internal/auditlog; the table only held admin-edited overrides.
//   - role / dept / post / job / storage / plugin rows are reference material.
//
// Everything is additionally written to full-dump.json for audit.
//
// Usage:
//
//	go run ./cmd/translation-export -dsn postgres://dragz_migrate:...@host:5432/dragz_local?sslmode=disable -out .tmp/translation-export
//
// Run it BEFORE deploying the binary that carries migration 106: after that
// migration applies, the data is gone.
package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	_ "github.com/lib/pq"
)

const defaultDSN = "postgres://dragz_migrate:dragz_migrate@172.27.192.145:5432/dragz_local?sslmode=disable"

// row is one sys_translation record.
type row struct {
	Code  string `json:"code"`
	Lang  string `json:"lang"`
	Value string `json:"value"`
}

// dictEntry groups a built-in dictionary type's English name and item labels.
// Nested objects avoid the dotted-key collision: "<type>" is both a name and
// the parent of item keys in the old "dict.<type>.<value>" spelling, so the
// frontend reads item labels as dict[type].items[value] instead of via t().
type dictEntry struct {
	Name  string            `json:"name,omitempty"`
	Items map[string]string `json:"items,omitempty"`
}

type draft struct {
	Menu map[string]string     `json:"menu"`
	Perm map[string]string     `json:"perm"`
	Dict map[string]*dictEntry `json:"dict"`
	Full map[string]map[string]string
}

func main() {
	dsn := flag.String("dsn", envOr("DRAGZ_MIGRATE_DSN", defaultDSN), "Postgres DSN with read access to sys_translation")
	out := flag.String("out", filepath.Join(".tmp", "translation-export"), "output directory for the JSON drafts")
	flag.Parse()

	db, err := sql.Open("postgres", *dsn)
	if err != nil {
		log.Fatalf("open dsn: %v", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		log.Fatalf("ping dsn: %v", err)
	}

	rows, err := loadRows(db)
	if err != nil {
		log.Fatalf("load sys_translation: %v", err)
	}
	log.Printf("loaded %d rows from sys_translation", len(rows))

	d := buildDraft(rows)

	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatalf("create output dir: %v", err)
	}
	if err := writeJSON(filepath.Join(*out, "frontend-draft.en.json"), d.frontend()); err != nil {
		log.Fatalf("write frontend draft: %v", err)
	}
	if err := writeJSON(filepath.Join(*out, "full-dump.json"), d.Full); err != nil {
		log.Fatalf("write full dump: %v", err)
	}
	log.Printf("wrote %s and %s", filepath.Join(*out, "frontend-draft.en.json"), filepath.Join(*out, "full-dump.json"))
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func loadRows(db *sql.DB) ([]row, error) {
	rs, err := db.Query(`SELECT code, lang, value FROM sys_translation ORDER BY code, lang`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()

	rows := []row{}
	for rs.Next() {
		var r row
		if err := rs.Scan(&r.Code, &r.Lang, &r.Value); err != nil {
			return nil, err
		}
		rows = append(rows, r)
	}
	return rows, rs.Err()
}

// buildDraft sorts every row into the namespaces the new design consumes. The
// full dump keeps code -> lang -> value so the dropped table stays
// reconstructable for audit.
func buildDraft(rows []row) *draft {
	d := &draft{
		Menu: map[string]string{},
		Perm: map[string]string{},
		Dict: map[string]*dictEntry{},
		Full: map[string]map[string]string{},
	}
	for _, r := range rows {
		byLang, ok := d.Full[r.Code]
		if !ok {
			byLang = map[string]string{}
			d.Full[r.Code] = byLang
		}
		byLang[r.Lang] = r.Value

		if r.Lang != "en" {
			continue
		}
		switch {
		case hasPrefix(r.Code, "menu."):
			d.Menu[trimPrefix(r.Code, "menu.")] = r.Value
		case hasPrefix(r.Code, "perm."):
			d.Perm[trimPrefix(r.Code, "perm.")] = r.Value
		case hasPrefix(r.Code, "dict."):
			d.fileDict(trimPrefix(r.Code, "dict."), r.Value)
		}
	}
	return d
}

// fileDict splits "sys_normal_disable" (type name) and
// "sys_normal_disable.0" (item label) at the last dot. A code that has already
// been filed the other way round is a data bug: the type name wins and the
// collision is reported instead of silently dropped.
func (d *draft) fileDict(key, value string) {
	for i := len(key) - 1; i > 0; i-- {
		if key[i] != '.' {
			continue
		}
		typeCode, item := key[:i], key[i+1:]
		entry, ok := d.Dict[typeCode]
		if !ok {
			entry = &dictEntry{Items: map[string]string{}}
			d.Dict[typeCode] = entry
		}
		if entry.Items == nil {
			entry.Items = map[string]string{}
		}
		if item == "name" {
			log.Printf("warning: dict item %q collides with the reserved items.name key", key)
		}
		entry.Items[item] = value
		return
	}
	entry, ok := d.Dict[key]
	if ok {
		if entry.Name != "" {
			log.Printf("warning: duplicate dict type name for %q (%q vs %q)", key, entry.Name, value)
		}
		entry.Name = value
		return
	}
	d.Dict[key] = &dictEntry{Name: value}
}

// frontend returns the draft shape the frontend locale merge consumes.
func (d *draft) frontend() map[string]any {
	return map[string]any{
		"menu": d.Menu,
		"perm": d.Perm,
		"dict": d.Dict,
	}
}

func hasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

func trimPrefix(s, prefix string) string {
	return s[len(prefix):]
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
