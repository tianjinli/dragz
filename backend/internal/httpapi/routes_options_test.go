package httpapi

import (
	"net/http"
	"reflect"
	"sort"
	"testing"
)

// TestPickerOptionRoutes locks the cross-page picker contract. Pages read
// options from another page's data (members picks roles/departments/positions,
// roles picks departments, departments picks leader candidates from members),
// so each /options route must accept the buttons of every page that calls it.
// It must also stay append-only: every accepted code is already declared by an
// earlier route, otherwise menuperm would mint a new button or move an existing
// button's method/path onto the picker route.
func TestPickerOptionRoutes(t *testing.T) {
	want := map[string][]string{
		http.MethodGet + " /api/system/options/departments": {
			"system:department:query",
			"system:role:query", "system:role:update", "system:role:grant", "system:role:grants",
			"system:member:query", "system:member:invite", "system:member:update",
		},
		http.MethodGet + " /api/system/options/positions": {
			"system:position:query",
			"system:member:query", "system:member:invite", "system:member:update",
		},
		http.MethodGet + " /api/system/options/roles": {
			"system:role:query",
			"system:member:query", "system:member:invite", "system:member:update",
		},
		http.MethodGet + " /api/tenant/options/members": {
			"system:member:query",
			"system:department:query", "system:department:create", "system:department:update",
		},
	}

	declared := make(map[string]bool)
	for _, route := range Routes() {
		key := route.Method + " " + route.Path
		expected, isOption := want[key]
		if !isOption {
			if route.Permission != "" {
				declared[route.Permission] = true
			}
			for _, code := range route.AnyOf {
				declared[code] = true
			}
			continue
		}
		if route.Permission != "" {
			t.Errorf("%s: options route uses Permission %q; it must use AnyOf", key, route.Permission)
		}
		if route.Platform {
			t.Errorf("%s: options route must not be Platform-gated", key)
		}
		if got := sortedCopy(route.AnyOf); !reflect.DeepEqual(got, sortedCopy(expected)) {
			t.Errorf("%s: AnyOf = %v, want %v", key, got, expected)
		}
		for _, code := range route.AnyOf {
			if !declared[code] {
				t.Errorf("%s: code %q is not declared earlier; the append-only invariant is broken", key, code)
			}
		}
		delete(want, key)
	}
	if len(want) > 0 {
		t.Errorf("missing option routes: %v", want)
	}
}

func sortedCopy(codes []string) []string {
	out := append([]string(nil), codes...)
	sort.Strings(out)
	return out
}
