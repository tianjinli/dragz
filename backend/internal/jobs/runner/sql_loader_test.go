package runner

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestSQLQueriesDefined keeps the embedded statement registry in sync with the
// code: every sqlQuery call in this package must have a matching
// `-- name: X` block in sql/*.sql, and the loader must resolve it.
func TestSQLQueriesDefined(t *testing.T) {
	refRe := regexp.MustCompile(`sqlQuery\("([A-Za-z0-9_]+)"\)`)
	refs := map[string]bool{}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range refRe.FindAllStringSubmatch(string(data), -1) {
			refs[m[1]] = true
		}
	}
	if len(refs) == 0 {
		t.Fatal("no sqlQuery references found — the extraction regexp or the loader is broken")
	}
	for name := range refs {
		s, ok := sqlStatements[name]
		if !ok {
			t.Errorf("sqlQuery(%q) has no `-- name: %s` block in sql/*.sql", name, name)
			continue
		}
		if strings.TrimSpace(s) == "" {
			t.Errorf("sqlQuery(%q) resolves to an empty statement", name)
		}
	}
}
