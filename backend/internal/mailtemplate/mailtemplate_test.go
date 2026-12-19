package mailtemplate

import (
	"errors"
	"strings"
	"testing"
)

func TestRegistryInvariants(t *testing.T) {
	all := All()
	if len(all) != 5 {
		t.Fatalf("registered templates = %d, want 5", len(all))
	}
	seen := map[string]bool{}
	for _, def := range all {
		if seen[def.Code] {
			t.Fatalf("duplicate template code %q", def.Code)
		}
		seen[def.Code] = true
		if def.Category == "" || def.Name(SourceLang) == "" || def.Name("en") == "" {
			t.Errorf("%s: missing category or names", def.Code)
		}
		for _, lang := range Languages {
			if strings.TrimSpace(def.DefaultSubject[lang]) == "" {
				t.Errorf("%s: missing default subject for %s", def.Code, lang)
			}
			if strings.TrimSpace(def.DefaultBody[lang]) == "" {
				t.Errorf("%s: missing default body for %s", def.Code, lang)
			}
			if strings.TrimSpace(def.DefaultText[lang]) == "" {
				t.Errorf("%s: missing default text for %s", def.Code, lang)
			}
			for _, variable := range def.Variables {
				if _, ok := def.MockVars[lang][variable.Name]; !ok {
					t.Errorf("%s: mock vars for %s miss %q", def.Code, lang, variable.Name)
				}
			}
		}
	}
	// Security templates cannot be disabled (the toggle is locked, the content
	// stays editable); the invite template remains disableable. The test mail
	// template is disable-locked as well.
	for _, code := range []string{CodeUserRegister, CodePasswordReset, CodeEmailChange, CodeMailConfigTest} {
		if def, _ := Get(code); !def.DisableLocked {
			t.Errorf("%s: security/test template must be disable-locked", code)
		}
	}
	if invite, _ := Get(CodeTenantInvite); invite.DisableLocked {
		t.Errorf("invite template should be disableable")
	}
	testMail, ok := Get(CodeMailConfigTest)
	if !ok || !testMail.DisableLocked {
		t.Fatalf("mail_config_test must stay registered and disable-locked")
	}
	if _, ok := testMail.Variable("sent_at"); !ok {
		t.Errorf("mail_config_test must expose the sent_at variable")
	}
}

func TestMergePriority(t *testing.T) {
	def, _ := Get(CodeEmailChange)
	override := &Content{Subject: "自定义主题"}
	merged := Merge(def, "en", override)
	if merged.Subject != "自定义主题" {
		t.Fatalf("override subject lost: %q", merged.Subject)
	}
	if merged.Content != def.DefaultBody["en"] || merged.TextContent != def.DefaultText["en"] {
		t.Fatalf("empty override fields must fall through to language default")
	}

	// Language without a default falls back to zh.
	def.DefaultBody["en"] = ""
	merged = Merge(def, "en", nil)
	if merged.Content != def.DefaultBody["zh"] {
		t.Fatalf("missing en default must fall back to zh")
	}
}

func TestRenderSubstitutesWhitelistAndEscapes(t *testing.T) {
	def, _ := Get(CodeEmailChange)
	subject, htmlBody, textBody, err := Render("zh", def, nil, map[string]string{
		"site_name":      "测试站点",
		"code":           `<b>123</b>`,
		"expire_minutes": "10",
		"unknown":        "SHOULD-NOT-APPEAR",
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(subject, "邮箱验证码") {
		t.Fatalf("unexpected subject: %q", subject)
	}
	if strings.Contains(htmlBody, "<b>123</b>") {
		t.Fatalf("untrusted variable was not HTML-escaped: %s", htmlBody)
	}
	if !strings.Contains(htmlBody, "&lt;b&gt;123&lt;/b&gt;") {
		t.Fatalf("escaped code missing from html: %s", htmlBody)
	}
	if strings.Contains(htmlBody, "SHOULD-NOT-APPEAR") || strings.Contains(textBody, "SHOULD-NOT-APPEAR") {
		t.Fatalf("non-whitelisted variable substituted")
	}
	if !strings.Contains(textBody, "<b>123</b>") || !strings.Contains(textBody, "10 分钟") {
		t.Fatalf("plain text body not rendered: %q", textBody)
	}
	if !strings.Contains(htmlBody, "测试站点") || !strings.Contains(htmlBody, "此邮件由系统自动发送") {
		t.Fatalf("shell missing brand or footer: %s", htmlBody)
	}
}

func TestRenderKeepsUnknownPlaceholder(t *testing.T) {
	def, _ := Get(CodeEmailChange)
	override := &Content{Subject: "Hi", Content: `<p>{{code}} {{typo}}</p>`, TextContent: "{{code}} {{typo}}"}
	_, htmlBody, textBody, err := Render("zh", def, override, map[string]string{"code": "999999"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(htmlBody, "{{typo}}") || !strings.Contains(textBody, "{{typo}}") {
		t.Fatalf("unknown placeholder must be preserved: %s / %s", htmlBody, textBody)
	}
}

func TestRenderDoesNotRescanSubstitutedValues(t *testing.T) {
	def, _ := Get(CodeTenantInvite)
	// A variable value that itself contains placeholders must be emitted
	// verbatim: single-pass substitution, no second expansion. The body's own
	// {{expires_at}} / {{invite_url}} placeholders expand legitimately (once
	// and twice respectively), so double expansion would raise the counts.
	_, htmlBody, textBody, err := Render("en", def, nil, map[string]string{
		"site_name":   "Dragz",
		"inviter":     "{{expires_at}}",
		"tenant_name": "{{invite_url}}",
		"invite_url":  "https://example.com/auth/invite/abc",
		"expires_at":  "SENTINEL-VALUE",
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if got := strings.Count(htmlBody, "SENTINEL-VALUE"); got != 1 {
		t.Fatalf("expires_at expanded %d times in html (want 1): %s", got, htmlBody)
	}
	if got := strings.Count(textBody, "SENTINEL-VALUE"); got != 1 {
		t.Fatalf("expires_at expanded %d times in text (want 1): %s", got, textBody)
	}
	if got := strings.Count(htmlBody, "https://example.com/auth/invite/abc"); got != 2 {
		t.Fatalf("invite_url expanded %d times in html (want 2): %s", got, htmlBody)
	}
	if !strings.Contains(htmlBody, "{{expires_at}}") || !strings.Contains(htmlBody, "{{invite_url}}") {
		t.Fatalf("variable values not emitted verbatim: %s", htmlBody)
	}
}

func TestShellUsesTransparentCanvasWithCenteredCard(t *testing.T) {
	def, _ := Get(CodeEmailChange)
	vars := map[string]string{"site_name": "Dragz", "code": "123456", "expire_minutes": "10"}
	_, htmlBody, _, err := Render("zh", def, nil, vars)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(htmlBody, "background:transparent") {
		t.Fatalf("page canvas must be transparent: %s", htmlBody)
	}
	if strings.Contains(htmlBody, "background:#ffffff;font-family") {
		t.Fatalf("shell must not paint a white page canvas: %s", htmlBody)
	}
	if !strings.Contains(htmlBody, "max-width:640px;margin:0 auto") {
		t.Fatalf("card wrapper must be centered at 640px: %s", htmlBody)
	}
	// The card still carries its own white surface so the body stays readable
	// on the dark preview canvas.
	if !strings.Contains(htmlBody, "overflow:hidden;background:#ffffff;") {
		t.Fatalf("card lost its white surface: %s", htmlBody)
	}
}

func TestRenderInviteTrustedURLAndJavascriptHref(t *testing.T) {
	def, _ := Get(CodeTenantInvite)
	_, htmlBody, _, err := Render("en", def, nil, map[string]string{
		"site_name":   "Dragz",
		"inviter":     "Alice",
		"tenant_name": "Acme",
		"invite_url":  "https://example.com/auth/invite/abc",
		"expires_at":  "2026-12-31 23:59",
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(htmlBody, `href="https://example.com/auth/invite/abc"`) {
		t.Fatalf("invite link missing from html: %s", htmlBody)
	}
	// A malicious value in a trusted slot still cannot smuggle javascript:.
	_, htmlBody, _, err = Render("en", def, nil, map[string]string{
		"site_name": "Dragz", "inviter": "Alice", "tenant_name": "Acme",
		"invite_url": "javascript:alert(1)", "expires_at": "soon",
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if strings.Contains(htmlBody, `href="javascript:`) {
		t.Fatalf("javascript: href survived sanitize: %s", htmlBody)
	}
}

func TestSanitizeStripsDangerousContent(t *testing.T) {
	input := `<p onclick="evil()">Hello <strong>world</strong></p>` +
		`<script>alert(1)</script><style>body{}</style><iframe src="x"></iframe>` +
		`<img src="x" onerror="alert(2)"><a href="javascript:alert(3)">bad</a>` +
		`<a href="https://example.com" target="_blank">ok</a><div class="x" style="color:red">wrap</div>`
	got := Sanitize(input)
	for _, forbidden := range []string{"<script", "<style", "<iframe", "<img", "onclick", "onerror", "javascript:", "target=", "class=", "style="} {
		if strings.Contains(strings.ToLower(got), forbidden) {
			t.Errorf("sanitized output still contains %q: %s", forbidden, got)
		}
	}
	for _, required := range []string{"<p>Hello <strong>world</strong></p>", `<a href="https://example.com">ok</a>`, "<div>wrap</div>"} {
		if !strings.Contains(got, required) {
			t.Errorf("sanitized output lost %q: %s", required, got)
		}
	}
}

func TestSanitizeKeepsPlaceholderHref(t *testing.T) {
	got := Sanitize(`<p><a href="{{invite_url}}">join</a></p>`)
	if !strings.Contains(got, `href="{{invite_url}}"`) {
		t.Fatalf("placeholder href stripped on save: %s", got)
	}
}

func TestValidateOverride(t *testing.T) {
	if err := ValidateOverride("fr", "s", "body"); !errors.Is(err, ErrUnsupportedLang) {
		t.Fatalf("unsupported language: err = %v, want ErrUnsupportedLang", err)
	}
	if err := ValidateOverride("zh", strings.Repeat("a", 501), "body"); !errors.Is(err, ErrSubjectTooLong) {
		t.Fatalf("oversized subject: err = %v, want ErrSubjectTooLong", err)
	}
	if err := ValidateOverride("zh", "s", "  "); !errors.Is(err, ErrContentEmpty) {
		t.Fatalf("empty content: err = %v, want ErrContentEmpty", err)
	}
	if err := ValidateOverride("en", "Subject", "<p>Body</p>"); err != nil {
		t.Fatalf("valid override rejected: %v", err)
	}
}

func TestNormalizeOverrideDropsDefaultSnapshots(t *testing.T) {
	def, _ := Get(CodeEmailChange)
	// A draft identical to the code default in every field normalizes to
	// "no difference" so the caller deletes the override row.
	full := Content{
		Subject:     def.DefaultSubject["zh"],
		Content:     Sanitize(def.DefaultBody["zh"]),
		TextContent: def.DefaultText["zh"],
	}
	if got := NormalizeOverride(def, "zh", full); got != (Content{}) {
		t.Fatalf("default snapshot not dropped: %+v", got)
	}
	// Only the real difference survives.
	partial := full
	partial.Subject = "自定义主题"
	got := NormalizeOverride(def, "zh", partial)
	if got.Subject != "自定义主题" || got.Content != "" || got.TextContent != "" {
		t.Fatalf("unexpected normalization: %+v", got)
	}
	// A field empty in the draft stays empty (falls through to the default).
	if got := NormalizeOverride(def, "zh", Content{Subject: "  ", Content: "<p>x</p>"}); got.Subject != "" {
		t.Fatalf("blank subject should stay blank: %+v", got)
	}
}
