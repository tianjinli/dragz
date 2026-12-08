package store

import (
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// MenuCodeFromName derives a directory/page sys_menu.code from a display name
// when the admin UI hides the field. CJK-only labels fall back to a time-based
// suffix so create/update still satisfies the NOT NULL unique code constraint.
func MenuCodeFromName(name string) string {
	var parts []string
	var current strings.Builder
	flush := func() {
		if current.Len() == 0 {
			return
		}
		parts = append(parts, current.String())
		current.Reset()
	}
	for _, r := range strings.TrimSpace(name) {
		switch {
		case unicode.IsLetter(r) && r <= unicode.MaxASCII:
			if unicode.IsUpper(r) {
				flush()
			}
			current.WriteRune(unicode.ToLower(r))
		case unicode.IsDigit(r):
			current.WriteRune(r)
		default:
			flush()
		}
	}
	flush()
	code := strings.Trim(strings.Join(parts, "_"), "_")
	if len(code) > 120 {
		code = strings.Trim(code[:120], "_")
	}
	if code == "" {
		return "menu_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return code
}

// MenuCodeFromRoutePath derives sys_menu.code from a directory/page route path.
// Internal paths use slash segments joined by underscores; external URLs use
// the host and path. Empty or unusable slugs fall back to MenuCodeFromName.
func MenuCodeFromRoutePath(routePath, name string) string {
	routePath = strings.TrimSpace(routePath)
	if routePath == "" {
		return MenuCodeFromName(name)
	}
	var segments []string
	switch {
	case strings.HasPrefix(routePath, "http://"), strings.HasPrefix(routePath, "https://"):
		u, err := url.Parse(routePath)
		if err != nil || strings.TrimSpace(u.Host) == "" {
			return MenuCodeFromName(name)
		}
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		for _, part := range strings.Split(host, ".") {
			if part = sanitizeMenuCodeSegment(part); part != "" {
				segments = append(segments, part)
			}
		}
		path := strings.Trim(u.Path, "/")
		if path != "" {
			for _, part := range strings.Split(path, "/") {
				if part = sanitizeMenuCodeSegment(part); part != "" {
					segments = append(segments, part)
				}
			}
		}
	case strings.HasPrefix(routePath, "/"):
		path := strings.TrimPrefix(routePath, "/")
		for _, part := range strings.Split(path, "/") {
			if part = sanitizeMenuCodeSegment(part); part != "" {
				segments = append(segments, part)
			}
		}
	default:
		return MenuCodeFromName(name)
	}
	code := strings.Trim(strings.Join(segments, "_"), "_")
	if len(code) > 120 {
		code = strings.Trim(code[:120], "_")
	}
	if code == "" {
		return MenuCodeFromName(name)
	}
	return code
}

func sanitizeMenuCodeSegment(segment string) string {
	segment = strings.ToLower(strings.TrimSpace(segment))
	if segment == "" {
		return ""
	}
	var b strings.Builder
	lastUnderscore := false
	for _, r := range segment {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore && b.Len() > 0 {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}
