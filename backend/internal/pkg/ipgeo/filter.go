package ipgeo

import (
	"strings"
)

// Kind is a coarse IP-class used when filtering online-user rows by 归属地.
type Kind string

const (
	KindPrivate      Kind = "private"
	KindLoopback     Kind = "loopback"
	KindLinkLocal    Kind = "link_local"
	KindUnspecified  Kind = "unspecified"
	KindPublic       Kind = "public"
)

// MatchKinds maps a free-text 归属地 filter onto zero or more Kind values.
// localized maps message IDs (LabelPrivate, …) to the UI language label.
// An empty filter means “no location constraint” (nil result).
// A non-empty filter that matches nothing returns an empty non-nil slice so
// callers can force zero rows.
func MatchKinds(filter string, localized map[string]string) []Kind {
	raw := strings.TrimSpace(filter)
	if raw == "" {
		return nil
	}
	needle := strings.ToLower(raw)
	candidates := []struct {
		kind  Kind
		id    string
		extra []string
	}{
		{KindPrivate, LabelPrivate, []string{"private", "lan", "intranet"}},
		{KindLoopback, LabelLoopback, []string{"loopback", "localhost"}},
		{KindLinkLocal, LabelLinkLocal, []string{"link-local", "link_local", "linklocal"}},
		{KindUnspecified, LabelUnspecified, []string{"unspecified"}},
		{KindPublic, "", []string{"public", "公网", "公網"}},
	}
	matched := make([]Kind, 0, len(candidates))
	seen := map[Kind]bool{}
	add := func(kind Kind) {
		if seen[kind] {
			return
		}
		seen[kind] = true
		matched = append(matched, kind)
	}
	for _, c := range candidates {
		label := ""
		if c.id != "" {
			if localized != nil {
				label = localized[c.id]
			}
			if label == "" {
				label = c.id
			}
		}
		haystacks := append([]string{c.id, label}, c.extra...)
		for _, hay := range haystacks {
			if hay == "" {
				continue
			}
			if strings.Contains(strings.ToLower(hay), needle) || strings.Contains(needle, strings.ToLower(hay)) {
				add(c.kind)
				break
			}
		}
	}
	return matched
}
