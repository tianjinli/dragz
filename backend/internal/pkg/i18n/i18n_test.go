package i18n

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStoredMessageRendersInReaderLanguage(t *testing.T) {
	translator, err := NewTranslator()
	if err != nil {
		t.Fatalf("NewTranslator: %v", err)
	}
	raw := StoredMessage("errors.plugin.dependency_disabled_detail", map[string]any{"Plugins": "mall"})
	if !strings.HasPrefix(raw, storedPrefix) {
		t.Fatalf("stored value = %q, want the %q prefix", raw, storedPrefix)
	}

	cases := map[string]string{
		"zh": "依赖的插件未启用：mall",
		"en": "Required plugin disabled: mall",
	}
	for language, want := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Language", language)
		if got := translator.LocalizeStored(r, raw); got != want {
			t.Fatalf("%s: LocalizeStored = %q, want %q", language, got, want)
		}
	}
}

func TestInviteNotifyRendersInReaderLanguage(t *testing.T) {
	translator, err := NewTranslator()
	if err != nil {
		t.Fatalf("NewTranslator: %v", err)
	}
	data := map[string]any{
		"TenantName": "Acme",
		"Link":       "/auth/invite/tok",
		"ExpiresAt":  "2026-12-20 15:04",
	}
	title := StoredMessage("invite.notify.title", data)
	body := StoredMessage("invite.notify.html", data)

	zh := httptest.NewRequest("GET", "/", nil)
	zh.Header.Set("Accept-Language", "zh")
	if got := translator.LocalizeStored(zh, title); got != "邀请加入 Acme" {
		t.Fatalf("zh title = %q", got)
	}
	zhBody := translator.LocalizeStored(zh, body)
	for _, want := range []string{"您好，", "「Acme」", `href="/auth/invite/tok"`, "接受邀请", "2026-12-20 15:04", "系统团队"} {
		if !strings.Contains(zhBody, want) {
			t.Fatalf("zh body missing %q in %q", want, zhBody)
		}
	}

	en := httptest.NewRequest("GET", "/", nil)
	en.Header.Set("Accept-Language", "en")
	if got := translator.LocalizeStored(en, title); got != "Invitation to Acme" {
		t.Fatalf("en title = %q", got)
	}
	enBody := translator.LocalizeStored(en, body)
	for _, want := range []string{"Hello,", "join Acme", `href="/auth/invite/tok"`, "Accept invitation", "The System Team"} {
		if !strings.Contains(enBody, want) {
			t.Fatalf("en body missing %q in %q", want, enBody)
		}
	}
}

// Background senders (outbound mail) have no request to read Accept-Language
// from, so they translate against a language captured earlier.
func TestTByLangRendersWithoutRequest(t *testing.T) {
	translator, err := NewTranslator()
	if err != nil {
		t.Fatalf("NewTranslator: %v", err)
	}
	cases := map[string]string{
		"zh": "邮箱验证码",
		"en": "Email verification code",
	}
	for lang, want := range cases {
		if got := translator.TByLang(lang, "mail.verify_subject"); got != want {
			t.Fatalf("%s subject = %q, want %q", lang, got, want)
		}
	}

	body := translator.TByLang("en", "mail.verify_body", map[string]any{"Code": "123456", "Minutes": 10})
	for _, want := range []string{"123456", "valid for 10 minutes"} {
		if !strings.Contains(body, want) {
			t.Fatalf("verify body missing %q in %q", want, body)
		}
	}

	invite := translator.TByLang("en", "mail.invite_body", map[string]any{
		"Inviter":    "Ada",
		"TenantName": "Acme",
		"Link":       "/auth/invite/tok",
		"ExpiresAt":  "2026-12-20 15:04",
	})
	for _, want := range []string{"Ada", "Acme", "/auth/invite/tok", "2026-12-20 15:04"} {
		if !strings.Contains(invite, want) {
			t.Fatalf("invite body missing %q in %q", want, invite)
		}
	}
}

func TestLocalizeStoredAcceptsBareKeyAndLegacyText(t *testing.T) {
	translator, err := NewTranslator()
	if err != nil {
		t.Fatalf("NewTranslator: %v", err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Language", "en")

	if got := translator.LocalizeStored(r, "login_log.reason.account_disabled"); got != "Account is disabled" {
		t.Fatalf("bare key = %q, want translated text", got)
	}
	// Rows written before failure reasons became message IDs keep their text.
	if got := translator.LocalizeStored(r, "用户名或密码错误"); got != "用户名或密码错误" {
		t.Fatalf("legacy text = %q, want it returned unchanged", got)
	}
	if got := translator.LocalizeStored(r, ""); got != "" {
		t.Fatalf("empty = %q, want empty", got)
	}
}
