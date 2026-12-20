package mailtemplate

import (
	"errors"
	"fmt"
	"html"
	"strings"
)

// ErrInvalidTemplate is returned when a render is requested for an unknown
// template code.
var ErrInvalidTemplate = errors.New("mailtemplate: unknown template")

// Content is one language's editable template fields. A zero field means
// "not overridden" when it arrives as an override; after Merge every field is
// populated with the effective value.
type Content struct {
	Subject     string `json:"subject"`
	Content     string `json:"content"`
	TextContent string `json:"textContent"`
}

// Merge resolves the effective content for lang: override → code default in
// lang → code default in zh. Empty override fields fall through, so an
// administrator can override only the subject and keep the default body.
func Merge(def Definition, lang string, override *Content) Content {
	lang = NormalizeLang(lang)
	effective := Content{
		Subject:     def.DefaultSubject[lang],
		Content:     def.DefaultBody[lang],
		TextContent: def.DefaultText[lang],
	}
	if strings.TrimSpace(effective.Subject) == "" {
		effective.Subject = def.DefaultSubject[SourceLang]
	}
	if strings.TrimSpace(effective.Content) == "" {
		effective.Content = def.DefaultBody[SourceLang]
	}
	if strings.TrimSpace(effective.TextContent) == "" {
		effective.TextContent = def.DefaultText[SourceLang]
	}
	if override != nil {
		if strings.TrimSpace(override.Subject) != "" {
			effective.Subject = override.Subject
		}
		if strings.TrimSpace(override.Content) != "" {
			effective.Content = override.Content
		}
		if strings.TrimSpace(override.TextContent) != "" {
			effective.TextContent = override.TextContent
		}
	}
	return effective
}

// NormalizeOverride blanks every field that still equals the code default, so
// an override row only stores real differences. Without this, an editor that
// starts from the merged effective content would snapshot the defaults into
// the database on the first save, permanently freezing them against future
// code-default updates. A fully-empty result means the caller should delete
// the override row instead of writing empty strings.
func NormalizeOverride(def Definition, lang string, override Content) Content {
	base := Merge(def, lang, nil)
	normalized := Content{
		Subject:     strings.TrimSpace(override.Subject),
		Content:     strings.TrimSpace(override.Content),
		TextContent: strings.TrimSpace(override.TextContent),
	}
	if normalized.Subject == strings.TrimSpace(base.Subject) {
		normalized.Subject = ""
	}
	if normalized.Content != "" && normalized.Content == Sanitize(base.Content) {
		normalized.Content = ""
	}
	if normalized.TextContent == strings.TrimSpace(base.TextContent) {
		normalized.TextContent = ""
	}
	return normalized
}

// Render produces the final message for one send: effective content merged,
// variables substituted from the template's whitelist, the HTML fragment
// sanitized, and the code-owned branded shell wrapped around it. The returned
// values are always complete: a bad override degrades to defaults instead of
// failing the security flows.
func Render(lang string, def Definition, override *Content, vars map[string]string) (subject, htmlBody, textBody string, err error) {
	if def.Code == "" {
		return "", "", "", ErrInvalidTemplate
	}
	lang = NormalizeLang(lang)
	effective := Merge(def, lang, override)
	subject = substitute(def, effective.Subject, vars, false)
	subject = strings.Join(strings.Fields(subject), " ")
	textBody = substitute(def, effective.TextContent, vars, false)
	fragment := substitute(def, effective.Content, vars, true)
	fragment = Sanitize(fragment)
	siteName := strings.TrimSpace(vars["site_name"])
	if siteName == "" {
		siteName = DefaultSiteName(lang)
	}
	htmlBody = Shell(lang, siteName, fragment)
	return subject, htmlBody, textBody, nil
}

// RenderCode renders a registered template by code.
func RenderCode(code, lang string, override *Content, vars map[string]string) (subject, htmlBody, textBody string, err error) {
	def, ok := Get(code)
	if !ok {
		return "", "", "", fmt.Errorf("%w: %s", ErrInvalidTemplate, code)
	}
	return Render(lang, def, override, vars)
}

// substitute replaces whitelisted {{name}} placeholders in a single
// left-to-right pass. Substituted values are emitted verbatim and never
// re-scanned, so a value that itself contains "{{...}}" (a tenant name, an
// inviter nickname, a site name) cannot expand into another variable's
// value. Placeholders outside the template's whitelist — or whitelisted ones
// with no value in vars — are left untouched on purpose so a typo in an
// operator edit is visible instead of silently empty. When htmlEscape is
// true untrusted values are HTML-escaped; trusted URL variables are inserted
// raw (the fragment is sanitized afterwards, which still rejects javascript:
// URLs).
func substitute(def Definition, template string, vars map[string]string, htmlEscape bool) string {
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
		variable, known := def.Variable(name)
		value, present := vars[name]
		if !known || !present {
			// Keep the placeholder text verbatim and resume after it.
			out.WriteString(template[:end+2])
			template = template[end+2:]
			continue
		}
		out.WriteString(template[:start])
		if htmlEscape && !variable.Trusted {
			value = html.EscapeString(value)
		}
		out.WriteString(value)
		template = template[end+2:]
	}
}

// Shell wraps a body fragment in the branded mail layout. The shell is code
// controlled and never editable: brand header, fragment slot, system footer.
// The page canvas is transparent on purpose: the preview embeds this exact
// HTML on the admin theme's canvas, and the card carries its own white
// surface, width and margins so sent mail renders the same everywhere. In
// dark-mode preview the admin frontend injects an override style to re-theme
// the card client-side; sent mail is never affected.
func Shell(lang, siteName, fragment string) string {
	lang = NormalizeLang(lang)
	if strings.TrimSpace(siteName) == "" {
		siteName = DefaultSiteName(lang)
	}
	footer := "此邮件由系统自动发送，请勿回复。"
	if lang == "en" {
		footer = "This email was sent automatically by the system; please do not reply."
	}
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s" style="background:transparent;">
<body style="margin:0;padding:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:transparent;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;color:#1c1e21;">
  <div style="width:100%%;max-width:640px;margin:0 auto;padding:24px 16px;box-sizing:border-box;">
    <div style="border:1px solid #e4e6eb;border-radius:12px;overflow:hidden;background:#ffffff;">
      <div style="padding:12px 20px;background:#f0f2f5;font-size:13px;font-weight:600;color:#1c1e21;">%s</div>
      <div style="padding:24px 20px;font-size:15px;line-height:1.6;color:#1c1e21;">
        %s
      </div>
      <div style="padding:12px 20px;border-top:1px solid #e4e6eb;background:#fafafa;font-size:12px;color:#8a8d91;">%s</div>
    </div>
  </div>
</body>
</html>`, htmlLangTag(lang), html.EscapeString(siteName), fragment, html.EscapeString(footer))
}

// htmlLangTag maps a resolved content language to the mail document's lang
// attribute; Chinese renders as the regional tag the admin UI uses.
func htmlLangTag(lang string) string {
	if NormalizeLang(lang) == SourceLang {
		return "zh-CN"
	}
	return "en"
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

// Validation failures are sentinel errors: callers classify them with
// errors.Is, never by matching the message text.
var (
	ErrUnsupportedLang = errors.New("mailtemplate: unsupported language")
	ErrSubjectTooLong  = errors.New("mailtemplate: subject too long")
	ErrContentEmpty    = errors.New("mailtemplate: content is empty")
)

// ValidateOverride checks the operator-supplied fields before persisting:
// lang must be supported, subject ≤ 500 runes, body non-empty for editable
// templates. The body is sanitized by the caller (or here) before saving.
func ValidateOverride(lang, subject, content string) error {
	normalized := strings.ToLower(strings.TrimSpace(lang))
	if normalized != "zh" && normalized != "en" {
		return ErrUnsupportedLang
	}
	if len([]rune(strings.TrimSpace(subject))) > 500 {
		return ErrSubjectTooLong
	}
	if strings.TrimSpace(content) == "" {
		return ErrContentEmpty
	}
	return nil
}
