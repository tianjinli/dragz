// Package migrations is the ordered, append-only history of the core schema.
//
// PostgreSQL init runs these files on an empty data directory. admin-api
// records each file in schema_migration and applies only the ones that are
// not yet recorded. The version is the filename without ".sql"; the three-digit
// prefix must be unique so a ledger keyed by version cannot collide.
package migrations

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

//go:embed *.sql
var files embed.FS

// File is one core migration.
type File struct {
	Version  string // "086_drop_menu_route_name"
	Prefix   string // "086"
	SQL      string
	Checksum string
}

// List returns every embedded migration, ordered by version.
func List() ([]File, error) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return nil, fmt.Errorf("read core migrations: %w", err)
	}
	out := make([]File, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		body, err := fs.ReadFile(files, entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", entry.Name(), err)
		}
		file, err := Parse(entry.Name(), string(body))
		if err != nil {
			return nil, err
		}
		out = append(out, file)
	}
	return Assemble(out)
}

// Parse checks one filename and hashes its body.
func Parse(name, body string) (File, error) {
	if !strings.HasSuffix(name, ".sql") {
		return File{}, fmt.Errorf("core migration %q must end in .sql", name)
	}
	version := strings.TrimSuffix(name, ".sql")
	prefix, _, ok := strings.Cut(version, "_")
	if !ok || len(prefix) != 3 || !digits(prefix) || !restOK(version[4:]) {
		return File{}, fmt.Errorf("core migration %q must match NNN_snake_name.sql", name)
	}
	sum := sha256.Sum256([]byte(body))
	return File{
		Version:  version,
		Prefix:   prefix,
		SQL:      body,
		Checksum: hex.EncodeToString(sum[:]),
	}, nil
}

// Assemble sorts files by version and rejects a repeated three-digit prefix.
func Assemble(list []File) ([]File, error) {
	seen := make(map[string]string, len(list))
	for _, file := range list {
		if other, dup := seen[file.Prefix]; dup {
			return nil, fmt.Errorf("core migration prefix %s is used by %s and %s", file.Prefix, other, file.Version)
		}
		seen[file.Prefix] = file.Version
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Version < list[j].Version })
	return list, nil
}

func digits(value string) bool {
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return value != ""
}

func restOK(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}
