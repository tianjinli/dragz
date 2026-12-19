package mailtemplate

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// allowedTags is the HTML subset a template body fragment may keep. It covers
// what the admin RichTextEditor emits (p/h2/h3/strong/em/u/s/blockquote/lists/
// links/code/pre/br) plus the table markup operators commonly paste.
var allowedTags = map[string]bool{
	"p": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"div": true, "span": true,
	"strong": true, "em": true, "b": true, "i": true, "u": true, "s": true, "strike": true,
	"a": true, "ul": true, "ol": true, "li": true, "br": true, "hr": true,
	"blockquote": true, "pre": true, "code": true,
	"table": true, "thead": true, "tbody": true, "tfoot": true, "tr": true, "th": true, "td": true,
}

// dropTags are removed together with their subtree: executable or layout
// breaking content that has no business in an email body fragment.
var dropTags = map[string]bool{
	"script": true, "style": true, "iframe": true, "frame": true, "frameset": true,
	"img": true, "image": true, "picture": true, "video": true, "audio": true, "source": true,
	"object": true, "embed": true, "applet": true, "svg": true, "math": true,
	"form": true, "input": true, "button": true, "textarea": true, "select": true, "option": true,
	"link": true, "meta": true, "base": true, "title": true, "head": true,
}

// allowedAttrs is the per-element attribute whitelist. Everything else — every
// on* event handler, style, class, id — is dropped.
var allowedAttrs = map[string]map[string]bool{
	"a":  {"href": true, "title": true},
	"td": {"colspan": true, "rowspan": true},
	"th": {"colspan": true, "rowspan": true},
}

var voidTags = map[string]bool{
	"br": true, "hr": true,
}

// placeholderAttrRe matches a whole attribute value that is a single template
// placeholder, e.g. href="{{invite_url}}". Save-time sanitize keeps it; render
// substitutes the value and sanitizes again, so an untrusted value that turns
// into javascript: is still stripped before delivery.
var placeholderAttrRe = regexp.MustCompile(`^\{\{[a-z_]+\}\}$`)

func safeHref(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	if placeholderAttrRe.MatchString(trimmed) {
		return true
	}
	lower := strings.ToLower(trimmed)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// Sanitize strips everything outside the body-fragment whitelist: disallowed
// elements are either dropped with their subtree (scripts, styles, iframes,
// images, forms...) or unwrapped (unknown wrappers keep their text), every
// attribute outside allowedAttrs is removed, and anchors keep only http/https
// (or placeholder) hrefs. It never fails: malformed input is escaped to text.
func Sanitize(input string) string {
	if strings.TrimSpace(input) == "" {
		return ""
	}
	context := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(input), context)
	if err != nil {
		return html.EscapeString(input)
	}
	var buf strings.Builder
	for _, node := range nodes {
		renderSanitized(&buf, node)
	}
	return strings.TrimSpace(buf.String())
}

func renderSanitized(buf *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		buf.WriteString(html.EscapeString(n.Data))
	case html.ElementNode:
		name := strings.ToLower(n.Data)
		if dropTags[name] {
			return
		}
		if !allowedTags[name] {
			for child := n.FirstChild; child != nil; child = child.NextSibling {
				renderSanitized(buf, child)
			}
			return
		}
		buf.WriteString("<")
		buf.WriteString(name)
		allowed := allowedAttrs[name]
		for _, attr := range n.Attr {
			key := strings.ToLower(attr.Key)
			if !allowed[key] {
				continue
			}
			if key == "href" && !safeHref(attr.Val) {
				continue
			}
			buf.WriteString(" ")
			buf.WriteString(key)
			buf.WriteString(`="`)
			buf.WriteString(html.EscapeString(attr.Val))
			buf.WriteString(`"`)
		}
		buf.WriteString(">")
		if voidTags[name] {
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			renderSanitized(buf, child)
		}
		buf.WriteString("</")
		buf.WriteString(name)
		buf.WriteString(">")
	default:
		// Comments, doctypes and anything else are dropped.
	}
}
