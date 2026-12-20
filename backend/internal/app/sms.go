package app

import (
	"context"
	"errors"

	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/sms"
	"dragz-admin/backend/internal/smstemplate"
	"dragz-admin/backend/internal/store"
)

// ConfigSmsSender is the system-level SMS sender. It reads the enabled default
// sys_sms_config row and the scene template overrides on every send, so an
// operator edits the gateway in 配置管理 → 短信配置 and the next message uses
// it — no restart, no cache to invalidate.
type ConfigSmsSender struct {
	auth    *store.AuthRepository
	secrets *security.SecretBox
}

// NewConfigSmsSender builds the sender; both dependencies are always present
// in NewContext, so the result is never nil.
func NewConfigSmsSender(auth *store.AuthRepository, secrets *security.SecretBox) *ConfigSmsSender {
	return &ConfigSmsSender{auth: auth, secrets: secrets}
}

// Configured reports whether a usable default gateway exists. Handlers refuse
// SMS-only actions up front instead of failing at send time.
func (s *ConfigSmsSender) Configured(ctx context.Context) bool {
	_, err := s.auth.DefaultSmsConfig(ctx)
	return err == nil
}

// SendTemplate resolves one scene template and sends it to phone through the
// default gateway. The template's enabled flag, per-language content override
// and per-scene provider template id come from sys_sms_template; the gateway
// credentials come from sys_sms_config. A disabled or unknown scene template
// refuses the send rather than falling back to something unreviewed.
func (s *ConfigSmsSender) SendTemplate(ctx context.Context, code, phone, lang string, vars map[string]string) error {
	config, err := s.auth.DefaultSmsConfig(ctx)
	if err != nil {
		return sms.ErrUnconfigured
	}
	def, ok := smstemplate.Get(code)
	if !ok {
		return smstemplate.ErrInvalidTemplate
	}
	row, err := s.auth.SmsTemplateByCode(ctx, code)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	// A missing catalogue row (e.g. a deployment whose ledger predates the
	// seed migration) degrades to "enabled, code default" so verification
	// codes never stop over template data. Mirrors loadSmsTemplate.
	if err == nil && !row.Enabled {
		return &sms.ErrSendFailed{Provider: config.Provider, Detail: "template disabled"}
	}
	accessKey, err := s.secrets.Decrypt(config.AccessKey)
	if err != nil {
		return err
	}
	secretKey, err := s.secrets.Decrypt(config.SecretKey)
	if err != nil {
		return err
	}
	var override *smstemplate.Content
	if contents, err := s.auth.SmsTemplateContentsByCode(ctx, code); err == nil {
		if content, found := contents[smstemplate.NormalizeLang(lang)]; found {
			override = &smstemplate.Content{Content: content.Content}
		}
	}
	rendered, err := smstemplate.Render(lang, def, override, vars)
	if err != nil {
		return err
	}
	templateID := row.ProviderTemplateID
	if templateID == "" {
		templateID = config.TemplateID
	}
	sender, err := sms.New(sms.Gateway{
		Provider: config.Provider, AccessKey: accessKey, SecretKey: secretKey,
		AppID: config.AppID, SignName: config.SignName,
		Region: config.Region, Endpoint: config.Endpoint,
	})
	if err != nil {
		return err
	}
	return sender.Send(ctx, sms.Message{
		Phone: phone, TemplateID: templateID,
		Params: vars, ParamOrder: smstemplate.ParamOrder(def, vars),
		Content: rendered,
	})
}
