package smstemplate

import (
	"errors"
	"strings"
)

// ErrInvalidTemplate is returned when a render is requested for an unknown
// template code.
var ErrInvalidTemplate = errors.New("smstemplate: unknown template")

// Content is one language's editable template field. A zero field means
// "not overridden" when it arrives as an override; after Merge it is the
// effective value.
type Content struct {
	Content string `json:"content"`
}

// Merge resolves the effective content for lang: override → code default in
// lang → code default in zh. An empty override falls through.
func Merge(def Definition, lang string, override *Content) Content {
	lang = NormalizeLang(lang)
	effective := Content{Content: def.DefaultContent[lang]}
	if strings.TrimSpace(effective.Content) == "" {
		effective.Content = def.DefaultContent[SourceLang]
	}
	if override != nil && strings.TrimSpace(override.Content) != "" {
		effective.Content = override.Content
	}
	return effective
}

// NormalizeOverride blanks the field when it still equals the code default, so
// an override row only stores real differences. An empty result means the
// caller should delete the override row instead of writing an empty string.
func NormalizeOverride(def Definition, lang string, override Content) Content {
	base := Merge(def, lang, nil)
	normalized := Content{Content: strings.TrimSpace(override.Content)}
	if normalized.Content != "" && normalized.Content == strings.TrimSpace(base.Content) {
		normalized.Content = ""
	}
	return normalized
}

// Render produces the final message text for one send: effective content
// merged, whitelisted {{name}} placeholders substituted. The result is always
// complete: a bad override degrades to defaults instead of failing the
// security flows.
func Render(lang string, def Definition, override *Content, vars map[string]string) (string, error) {
	if def.Code == "" {
		return "", ErrInvalidTemplate
	}
	effective := Merge(def, lang, override)
	return substitute(def, effective.Content, vars), nil
}

// RenderCode renders a registered template by code.
func RenderCode(code, lang string, override *Content, vars map[string]string) (string, error) {
	def, ok := Get(code)
	if !ok {
		return "", ErrInvalidTemplate
	}
	return Render(lang, def, override, vars)
}

// substitute replaces whitelisted {{name}} placeholders in a single
// left-to-right pass. Substituted values are emitted verbatim and never
// re-scanned, so a value that itself contains "{{...}}" cannot expand into
// another variable's value. Placeholders outside the template's whitelist —
// or whitelisted ones with no value in vars — are left untouched on purpose so
// a typo in an operator edit is visible instead of silently empty.
func substitute(def Definition, template string, vars map[string]string) string {
	if template == "" || len(vars) == 0 {
		return template
	}
	var out strings.Builder
	for {
		start := strings.Index(template, "{{")
		if start < 0 {
			out.WriteString(template)
			return out.String()
		}
		end := strings.Index(template[start:], "}}")
		if end < 0 {
			// No closing delimiter: the rest is literal text.
			out.WriteString(template)
			return out.String()
		}
		end += start
		name := template[start+2 : end]
		_, known := def.Variable(name)
		value, present := vars[name]
		if !known || !present {
			// Keep the placeholder text verbatim and resume after it.
			out.WriteString(template[:end+2])
			template = template[end+2:]
			continue
		}
		out.WriteString(template[:start])
		out.WriteString(value)
		template = template[end+2:]
	}
}

// MockVars returns the preview/test variable set for lang, merged with the
// default site name so previews never show an empty brand.
func MockVars(def Definition, lang string) map[string]string {
	lang = NormalizeLang(lang)
	out := make(map[string]string, len(def.Variables))
	for _, variable := range def.Variables {
		out[variable.Name] = ""
	}
	for name, value := range def.MockVars[lang] {
		out[name] = value
	}
	if strings.TrimSpace(out["site_name"]) == "" {
		if _, ok := out["site_name"]; ok {
			out["site_name"] = DefaultSiteName(lang)
		}
	}
	return out
}

// OrderedParams projects vars onto the template's declaration order and drops
// unknown or empty entries. Tencent Cloud templates use positional ${1} ${2}
// placeholders, so parameter order must follow the registered variable order.
func OrderedParams(def Definition, vars map[string]string) []string {
	params := make([]string, 0, len(def.Variables))
	for _, variable := range def.Variables {
		if value, ok := vars[variable.Name]; ok && strings.TrimSpace(value) != "" {
			params = append(params, value)
		}
	}
	return params
}

// ParamOrder returns the template's variable names that carry a value, in
// declaration order. Senders project them onto positional placeholders while
// Params carries the named view.
func ParamOrder(def Definition, vars map[string]string) []string {
	names := make([]string, 0, len(def.Variables))
	for _, variable := range def.Variables {
		if value, ok := vars[variable.Name]; ok && strings.TrimSpace(value) != "" {
			names = append(names, variable.Name)
		}
	}
	return names
}

// Validation failures are sentinel errors: callers classify them with
// errors.Is, never by matching the message text.
var (
	ErrUnsupportedLang = errors.New("smstemplate: unsupported language")
	ErrContentEmpty    = errors.New("smstemplate: content is empty")
	ErrContentTooLong  = errors.New("smstemplate: content too long")
)

// maxContentRunes is the persisted-content ceiling. SMS scenes are one to two
// segments long, but branded prefixes and translated bodies vary, so the
// editor allows generous headroom without letting an override become a letter.
const maxContentRunes = 1000

// ValidateOverride checks the operator-supplied fields before persisting:
// lang must be supported and content non-empty within the length ceiling.
func ValidateOverride(lang, content string) error {
	normalized := strings.ToLower(strings.TrimSpace(lang))
	if normalized != "zh" && normalized != "en" {
		return ErrUnsupportedLang
	}
	if strings.TrimSpace(content) == "" {
		return ErrContentEmpty
	}
	if len([]rune(content)) > maxContentRunes {
		return ErrContentTooLong
	}
	return nil
}
