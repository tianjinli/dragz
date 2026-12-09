package store

import (
	"embed"
	"fmt"
	"strings"
)

// sqlFS holds the SQL statements extracted out of this package's Go source.
// Every statement starts at a `-- name: X` marker in sql/*.sql; the text below
// the marker is the statement verbatim, byte-for-byte as it appeared inline
// before the extraction. Names are unique across the package's sql directory.
//
//go:embed sql
var sqlFS embed.FS

var sqlStatements = mustLoadSQL(sqlFS, "sql")

// mustLoadSQL parses `-- name:` marker files into a lookup table. It panics at
// startup on unreadable files so a broken embed fails fast, not on first query.
func mustLoadSQL(fsys embed.FS, dir string) map[string]string {
	out := make(map[string]string)
	entries, err := fsys.ReadDir(dir)
	if err != nil {
		panic(fmt.Sprintf("load embedded sql dir %q: %v", dir, err))
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		data, err := fsys.ReadFile(dir + "/" + entry.Name())
		if err != nil {
			panic(fmt.Sprintf("read embedded sql %s: %v", entry.Name(), err))
		}
		name := ""
		var body []string
		flush := func() {
			if name == "" {
				return
			}
			if _, dup := out[name]; dup {
				panic(fmt.Sprintf("duplicate SQL statement name %q in %s — -- name: markers must be unique", name, entry.Name()))
			}
			out[name] = strings.TrimSpace(strings.Join(body, "\n"))
			name, body = "", nil
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "-- name: ") {
				flush()
				name = strings.TrimSpace(strings.TrimPrefix(line, "-- name: "))
				continue
			}
			if name != "" {
				body = append(body, line)
			}
		}
		flush()
	}
	return out
}

// sqlQuery returns the named SQL statement extracted into sql/*.sql.
func sqlQuery(name string) string {
	s, ok := sqlStatements[name]
	if !ok {
		panic(fmt.Sprintf("store: unknown SQL statement %q (add it to internal/store/sql/*.sql under a -- name: marker)", name))
	}
	return s
}
