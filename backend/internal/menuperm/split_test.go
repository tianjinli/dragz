package menuperm

import "testing"

// TestSplitGrantSourcesForPageOwnButtons locks the grant inheritance for the
// permission codes split out of another page's shared button: existing roles
// and plan bindings must keep the access they had before the split.
func TestSplitGrantSourcesForPageOwnButtons(t *testing.T) {
	cases := map[string]string{
		"system:invite:query":  "system:member:invite:query",
		"system:invite:delete": "system:member:invite:delete",
		"system:job-log:query": "system:job:logs",
	}
	for code, want := range cases {
		if got := splitGrantSources[code]; got != want {
			t.Errorf("splitGrantSources[%q] = %q, want %q", code, got, want)
		}
	}
}
