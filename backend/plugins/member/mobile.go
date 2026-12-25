package member

import "strings"

// normalizeMobile canonicalizes a member mobile before it is written or looked
// up, so the global unique index on member_user.mobile cannot be bypassed by
// formatting differences (spaces, hyphens, +86 / 0086 / 86 prefixes).
//
// Only mainland numbers (11 digits starting with 1) are reduced to their bare
// form; any other value keeps its separators-stripped shape so international
// numbers are not mangled.
func normalizeMobile(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch r {
		case ' ', '\t', '\r', '\n', '-', '(', ')', '.':
			continue
		}
		b.WriteRune(r)
	}
	compact := b.String()
	for _, prefix := range []string{"+86", "0086", "86"} {
		if len(compact) == len(prefix)+11 && strings.HasPrefix(compact, prefix) && isMainlandMobile(compact[len(prefix):]) {
			return compact[len(prefix):]
		}
	}
	return compact
}

// isMainlandMobile reports whether value is 11 digits starting with 1.
func isMainlandMobile(value string) bool {
	if len(value) != 11 || value[0] != '1' {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}
