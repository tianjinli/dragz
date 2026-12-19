// Package mailtemplate owns the code-defined catalogue of system mail
// templates: their codes, categories, variable whitelists, HTML shell and
// default content. Operators edit per-language overrides stored in
// sys_mail_template_content; the database never invents or deletes a template.
//
// The merge model is the same as sys_config / sys_tenant_config: an override
// row only exists for content an administrator changed, and an absent row
// falls back to the code default (requested language, then zh).
package mailtemplate

import "strings"

// Template codes. These strings are persisted in sys_mail_template.code and
// snapshotted onto sys_mail_log.template_code — never rename them.
const (
	CodeUserRegister    = "user_register_code"
	CodePasswordReset   = "password_reset_code"
	CodeEmailChange     = "email_change_code"
	CodeTenantInvite    = "tenant_member_invite"
	CodeMailConfigTest  = "mail_config_test"
	CategorySecurity    = "security"
	CategoryMember      = "member"
	CategoryDiagnostics = "diagnostics"
	SourceLang          = "zh"
	DefaultSiteNameZh   = "Dragz 管理后台"
	DefaultSiteNameEn   = "Dragz Admin Console"
)

// Languages lists the editable content languages in display order. Chinese is
// the source language; English is the only translation target today (mirrors
// pkg/i18n.targetLanguages).
var Languages = []string{"zh", "en"}

// Variable is one placeholder a template supports. Label and Description carry
// both languages so the editor can render them in the operator's locale.
type Variable struct {
	Name        string            `json:"name"`
	Label       map[string]string `json:"label"`
	Description map[string]string `json:"description"`
	// Trusted marks a URL-valued variable that is substituted unescaped into
	// HTML (e.g. invite_url). Everything else is HTML-escaped on render.
	Trusted bool `json:"trusted,omitempty"`
}

// Definition is one built-in template. The struct is immutable at runtime;
// All returns copies of the slice elements. Every registered template is
// operator-editable; DisableLocked only guards the enabled toggle.
type Definition struct {
	Code     string
	Category string
	Names    map[string]string
	// DisableLocked marks templates that may not be turned off (security
	// verification codes, the fixed test mail).
	DisableLocked  bool
	Variables      []Variable
	MockVars       map[string]map[string]string
	DefaultSubject map[string]string
	DefaultBody    map[string]string
	DefaultText    map[string]string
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

func inviterVariable() Variable {
	return Variable{
		Name:  "inviter",
		Label: map[string]string{"zh": "邀请人", "en": "Inviter"},
		Description: map[string]string{
			"zh": "发出邀请的管理员名称",
			"en": "Display name of the administrator who sent the invite",
		},
	}
}

func tenantNameVariable() Variable {
	return Variable{
		Name:  "tenant_name",
		Label: map[string]string{"zh": "租户名称", "en": "Tenant name"},
		Description: map[string]string{
			"zh": "被邀请加入的租户名称",
			"en": "Name of the tenant being joined",
		},
	}
}

func inviteURLVariable() Variable {
	return Variable{
		Name:  "invite_url",
		Label: map[string]string{"zh": "邀请链接", "en": "Invite link"},
		Description: map[string]string{
			"zh": "接受邀请的完整链接（受信任地址，不做 HTML 转义）",
			"en": "Full acceptance link (trusted URL, substituted without HTML escaping)",
		},
		Trusted: true,
	}
}

func expiresAtVariable() Variable {
	return Variable{
		Name:  "expires_at",
		Label: map[string]string{"zh": "过期时间", "en": "Expiry time"},
		Description: map[string]string{
			"zh": "邀请链接的过期时间",
			"en": "When the invite link expires",
		},
	}
}

func sentAtVariable() Variable {
	return Variable{
		Name:  "sent_at",
		Label: map[string]string{"zh": "发送时间", "en": "Sent at"},
		Description: map[string]string{
			"zh": "测试邮件的发送时间",
			"en": "When the test mail was sent",
		},
	}
}

func codeTemplate(code, nameZh, nameEn, subjectZh, subjectEn, bodyZh, bodyEn, textZh, textEn string) Definition {
	return Definition{
		Code:     code,
		Category: CategorySecurity,
		Names:    map[string]string{"zh": nameZh, "en": nameEn},
		// Verification codes protect account flows: the enabled toggle stays
		// locked even though the content is editable.
		DisableLocked: true,
		Variables:     []Variable{siteNameVariable(), codeVariable(), expireMinutesVariable()},
		MockVars: map[string]map[string]string{
			"zh": {"site_name": DefaultSiteNameZh, "code": "123456", "expire_minutes": "10"},
			"en": {"site_name": DefaultSiteNameEn, "code": "123456", "expire_minutes": "10"},
		},
		DefaultSubject: map[string]string{"zh": subjectZh, "en": subjectEn},
		DefaultBody:    map[string]string{"zh": bodyZh, "en": bodyEn},
		DefaultText:    map[string]string{"zh": textZh, "en": textEn},
	}
}

var registry = []Definition{
	codeTemplate(
		CodeUserRegister,
		"注册验证码", "Registration Code",
		"注册验证码", "Registration verification code",
		`<p>请输入以下验证码来完成账号注册。</p><p><strong>验证码</strong></p><h2>{{code}}</h2><p>该验证码 {{expire_minutes}} 分钟内有效。如果并非本人操作，你可以忽略这封邮件。</p>`,
		`<p>Enter the verification code below to finish creating your account.</p><p><strong>Verification code</strong></p><h2>{{code}}</h2><p>This code is valid for {{expire_minutes}} minutes. If you did not request it, you can ignore this email.</p>`,
		"请输入以下验证码来完成账号注册。\n\n验证码\n{{code}}\n\n该验证码 {{expire_minutes}} 分钟内有效。如果并非本人操作，你可以忽略这封邮件。",
		"Enter the verification code below to finish creating your account.\n\nVerification code\n{{code}}\n\nThis code is valid for {{expire_minutes}} minutes. If you did not request it, you can ignore this email.",
	),
	codeTemplate(
		CodePasswordReset,
		"重置密码验证码", "Password Reset Code",
		"重置密码验证码", "Password reset verification code",
		`<p>请输入以下验证码来重置你的登录密码。</p><p><strong>验证码</strong></p><h2>{{code}}</h2><p>该验证码 {{expire_minutes}} 分钟内有效。如果并未申请重置密码，你可以忽略这封邮件。</p>`,
		`<p>Enter the verification code below to reset your password.</p><p><strong>Verification code</strong></p><h2>{{code}}</h2><p>This code is valid for {{expire_minutes}} minutes. If you did not request a password reset, you can ignore this email.</p>`,
		"请输入以下验证码来重置你的登录密码。\n\n验证码\n{{code}}\n\n该验证码 {{expire_minutes}} 分钟内有效。如果并未申请重置密码，你可以忽略这封邮件。",
		"Enter the verification code below to reset your password.\n\nVerification code\n{{code}}\n\nThis code is valid for {{expire_minutes}} minutes. If you did not request a password reset, you can ignore this email.",
	),
	codeTemplate(
		CodeEmailChange,
		"邮箱验证码", "Email Verification Code",
		"邮箱验证码", "Email verification code",
		`<p>请输入以下验证码来验证你的邮箱。</p><p><strong>验证码</strong></p><h2>{{code}}</h2><p>该验证码 {{expire_minutes}} 分钟内有效。如果并未申请验证码，你可以忽略这封邮件。</p>`,
		`<p>Enter the verification code below to verify your email address.</p><p><strong>Verification code</strong></p><h2>{{code}}</h2><p>This code is valid for {{expire_minutes}} minutes. If you did not request it, you can ignore this email.</p>`,
		"请输入以下验证码来验证你的邮箱。\n\n验证码\n{{code}}\n\n该验证码 {{expire_minutes}} 分钟内有效。如果并未申请验证码，你可以忽略这封邮件。",
		"Enter the verification code below to verify your email address.\n\nVerification code\n{{code}}\n\nThis code is valid for {{expire_minutes}} minutes. If you did not request it, you can ignore this email.",
	),
	{
		Code:          CodeTenantInvite,
		Category:      CategoryMember,
		Names:         map[string]string{"zh": "租户成员邀请", "en": "Tenant Member Invitation"},
		DisableLocked: false,
		Variables:     []Variable{siteNameVariable(), inviterVariable(), tenantNameVariable(), inviteURLVariable(), expiresAtVariable()},
		MockVars: map[string]map[string]string{
			"zh": {
				"site_name": DefaultSiteNameZh, "inviter": "管理员", "tenant_name": "示例租户",
				"invite_url": "https://example.com/auth/invite/demo-token", "expires_at": "2026-12-31 23:59",
			},
			"en": {
				"site_name": DefaultSiteNameEn, "inviter": "An administrator", "tenant_name": "Demo Tenant",
				"invite_url": "https://example.com/auth/invite/demo-token", "expires_at": "2026-12-31 23:59",
			},
		},
		DefaultSubject: map[string]string{
			"zh": "邀请加入 {{tenant_name}}",
			"en": "Invitation to join {{tenant_name}}",
		},
		DefaultBody: map[string]string{
			"zh": `<h2>您收到一份加入邀请</h2><p>{{inviter}} 邀请您加入「{{tenant_name}}」，接受后将进入该租户的工作台。</p><p><a href="{{invite_url}}">接受邀请</a></p><p>链接有效期至 {{expires_at}}，且仅可使用一次；若非您本人操作，可忽略此邮件。</p><p>按钮无效时复制此链接：{{invite_url}}</p>`,
			"en": `<h2>You have received an invitation</h2><p>{{inviter}} has invited you to join "{{tenant_name}}". Accepting will take you to that tenant's workspace.</p><p><a href="{{invite_url}}">Accept invitation</a></p><p>This link expires at {{expires_at}} and can be used only once. If you were not expecting it, you can ignore this email.</p><p>If the button doesn't work, copy this link: {{invite_url}}</p>`,
		},
		DefaultText: map[string]string{
			"zh": "您好，\n\n{{inviter}} 邀请您加入「{{tenant_name}}」。\n\n请打开以下链接接受邀请（仅可使用一次）：\n{{invite_url}}\n\n链接有效期至：{{expires_at}}\n若链接无法点击，请将其复制到浏览器地址栏打开。此邮件由系统发送，请勿回复。\n",
			"en": "Hello,\n\n{{inviter}} has invited you to join \"{{tenant_name}}\".\n\nOpen the link below to accept the invitation (it can be used only once):\n{{invite_url}}\n\nThis link expires at: {{expires_at}}\nIf the link is not clickable, copy it into your browser's address bar. This email was sent by the system; please do not reply.\n",
		},
	},
	{
		Code:          CodeMailConfigTest,
		Category:      CategoryDiagnostics,
		Names:         map[string]string{"zh": "邮件配置测试", "en": "Mail Configuration Test"},
		DisableLocked: true,
		Variables:     []Variable{sentAtVariable()},
		MockVars: map[string]map[string]string{
			"zh": {"sent_at": "2026-12-16 12:00:00"},
			"en": {"sent_at": "2026-12-16 12:00:00"},
		},
		DefaultSubject: map[string]string{
			"zh": "邮件配置测试",
			"en": "Mail configuration test",
		},
		DefaultBody: map[string]string{
			"zh": `<p>这是一封来自 Dragz 管理后台的测试邮件。</p><p>发送时间：{{sent_at}}</p><p>收到本邮件说明 SMTP 配置可用。</p>`,
			"en": `<p>This is a test email from the Dragz admin console.</p><p>Sent at: {{sent_at}}</p><p>Receiving it means the SMTP configuration works.</p>`,
		},
		DefaultText: map[string]string{
			"zh": "这是一封来自 Dragz 管理后台的测试邮件。\n发送时间：{{sent_at}}\n收到本邮件说明 SMTP 配置可用。",
			"en": "This is a test email from the Dragz admin console.\nSent at: {{sent_at}}\nReceiving it means the SMTP configuration works.",
		},
	},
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
