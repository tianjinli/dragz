// Package smstemplate owns the code-defined catalogue of system SMS scene
// templates: their codes, categories, variable whitelists and default content.
// Operators edit per-language overrides stored in sys_sms_template_content
// plus the per-scene provider template id; the database never invents or
// deletes a template.
//
// The merge model is the same as sys_config / sys_tenant_config: an override
// row only exists for content an administrator changed, and an absent row
// falls back to the code default (requested language, then zh).
//
// SMS is plain text: there is no HTML shell and no sanitizer. The rendered
// content goes to the gateway as-is — for aliyun / tencent the provider-side
// template renders the message (the platform content is documentation and the
// custom-gateway payload), for custom gateways the rendered text is the body.
package smstemplate

import "strings"

// Template codes. These strings are persisted in sys_sms_template.code —
// never rename them.
const (
	CodeUserRegister  = "user_register_code"
	CodePasswordReset = "password_reset_code"
	CodeEmailChange   = "email_change_code"
	CodeMobileChange  = "mobile_change_code"
	CategorySecurity  = "security"
	SourceLang        = "zh"
	DefaultSiteNameZh = "Dragz 管理后台"
	DefaultSiteNameEn = "Dragz Admin Console"
)

// Languages lists the editable content languages in display order. Chinese is
// the source language; English is the only translation target today (mirrors
// pkg/i18n.targetLanguages).
var Languages = []string{"zh", "en"}

// Variable is one placeholder a template supports. Label and Description carry
// both languages so the editor can render them in the operator's locale.
// Declaration order is also the Tencent TemplateParamSet order: provider
// templates use positional ${1} ${2} placeholders in this exact sequence.
type Variable struct {
	Name        string            `json:"name"`
	Label       map[string]string `json:"label"`
	Description map[string]string `json:"description"`
}

// Definition is one built-in template. The struct is immutable at runtime;
// All returns copies of the slice elements. Every registered template is
// operator-editable; DisableLocked only guards the enabled toggle.
type Definition struct {
	Code     string
	Category string
	Names    map[string]string
	// DisableLocked marks templates that may not be turned off (security
	// verification codes).
	DisableLocked bool
	Variables     []Variable
	MockVars      map[string]map[string]string
	DefaultContent map[string]string
}

// Name returns the display name in lang, falling back to zh.
func (d Definition) Name(lang string) string {
	if name := strings.TrimSpace(d.Names[NormalizeLang(lang)]); name != "" {
		return name
	}
	return d.Names[SourceLang]
}

// Variable returns the variable definition for name.
func (d Definition) Variable(name string) (Variable, bool) {
	for _, v := range d.Variables {
		if v.Name == name {
			return v, true
		}
	}
	return Variable{}, false
}

// NormalizeLang maps any request language to a supported content language.
func NormalizeLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "en", "en-us", "en_us", "engb", "en-gb":
		return "en"
	default:
		return SourceLang
	}
}

// DefaultSiteName is the fallback brand shown when the site settings carry no
// company name.
func DefaultSiteName(lang string) string {
	if NormalizeLang(lang) == "en" {
		return DefaultSiteNameEn
	}
	return DefaultSiteNameZh
}

func siteNameVariable() Variable {
	return Variable{
		Name:  "site_name",
		Label: map[string]string{"zh": "站点名称", "en": "Site name"},
		Description: map[string]string{
			"zh": "网站设置中的公司名称，未配置时使用系统默认名称",
			"en": "Company name from site settings; falls back to the built-in default",
		},
	}
}

func codeVariable() Variable {
	return Variable{
		Name:  "code",
		Label: map[string]string{"zh": "验证码", "en": "Verification code"},
		Description: map[string]string{
			"zh": "一次性数字验证码",
			"en": "One-time numeric verification code",
		},
	}
}

func expireMinutesVariable() Variable {
	return Variable{
		Name:  "expire_minutes",
		Label: map[string]string{"zh": "有效期（分钟）", "en": "Validity (minutes)"},
		Description: map[string]string{
			"zh": "验证码有效的分钟数",
			"en": "Number of minutes the code stays valid",
		},
	}
}

// codeTemplate builds one verification-code scene. The site_name variable is
// declared last so Tencent positional templates resolve ${1}=code, ${2}=minutes
// — the brand prefix is Aliyun/custom-only and rendered into the content.
func codeTemplate(code, nameZh, nameEn, contentZh, contentEn string) Definition {
	return Definition{
		Code:          code,
		Category:      CategorySecurity,
		Names:         map[string]string{"zh": nameZh, "en": nameEn},
		// Verification codes protect account flows: the enabled toggle stays
		// locked even though the content is editable.
		DisableLocked: true,
		Variables:     []Variable{codeVariable(), expireMinutesVariable(), siteNameVariable()},
		MockVars: map[string]map[string]string{
			"zh": {"site_name": DefaultSiteNameZh, "code": "123456", "expire_minutes": "10"},
			"en": {"site_name": DefaultSiteNameEn, "code": "123456", "expire_minutes": "10"},
		},
		DefaultContent: map[string]string{"zh": contentZh, "en": contentEn},
	}
}

var registry = []Definition{
	codeTemplate(
		CodeUserRegister,
		"注册验证码", "Registration Code",
		"【{{site_name}}】注册验证码 {{code}}，{{expire_minutes}} 分钟内有效。若非本人操作，请忽略本条短信。",
		"[{{site_name}}] Registration code {{code}}, valid for {{expire_minutes}} minutes. If you did not request it, ignore this message.",
	),
	codeTemplate(
		CodePasswordReset,
		"重置密码验证码", "Password Reset Code",
		"【{{site_name}}】重置密码验证码 {{code}}，{{expire_minutes}} 分钟内有效。若未申请重置密码，请忽略本条短信。",
		"[{{site_name}}] Password reset code {{code}}, valid for {{expire_minutes}} minutes. If you did not request a reset, ignore this message.",
	),
	codeTemplate(
		CodeEmailChange,
		"邮箱验证码", "Email Verification Code",
		"【{{site_name}}】邮箱验证 {{code}}，{{expire_minutes}} 分钟内有效。若非本人操作，请忽略本条短信。",
		"[{{site_name}}] Email verification code {{code}}, valid for {{expire_minutes}} minutes. If you did not request it, ignore this message.",
	),
	codeTemplate(
		CodeMobileChange,
		"手机号变更验证码", "Mobile Change Code",
		"【{{site_name}}】手机号变更验证码 {{code}}，{{expire_minutes}} 分钟内有效。若非本人操作，请忽略本条短信。",
		"[{{site_name}}] Mobile change code {{code}}, valid for {{expire_minutes}} minutes. If you did not request it, ignore this message.",
	),
}

// All returns every registered template in declaration order.
func All() []Definition {
	out := make([]Definition, len(registry))
	copy(out, registry)
	return out
}

// Get returns one template definition by code.
func Get(code string) (Definition, bool) {
	for _, def := range registry {
		if def.Code == code {
			return def, true
		}
	}
	return Definition{}, false
}

// Exists reports whether code is a registered template.
func Exists(code string) bool {
	_, ok := Get(code)
	return ok
}
