package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/mailer"
)

// ConfigMailer is the system-level mail sender. It reads the deployment's
// mail.* sys_config keys on every send, so an operator edits the SMTP account
// in 配置管理 → 邮件配置 and the next message uses it — no restart, no cache
// to invalidate. There is no separate on/off flag: a complete host + SMTP
// account means mail is enabled, and removing either key disables it. The
// sender address is derived from the account, so it is not a separate field.
// Unlike the notify plugin it exists independently of the plugin runtime:
// core features such as tenant invitations depend on it.
type ConfigMailer struct {
	auth    *store.AuthRepository
	secrets *security.SecretBox
}

// NewConfigMailer builds the sender; both dependencies are always present in
// NewContext, so the result is never nil.
func NewConfigMailer(auth *store.AuthRepository, secrets *security.SecretBox) *ConfigMailer {
	return &ConfigMailer{auth: auth, secrets: secrets}
}

// mailConfigKeys maps every mail.* sys_config key. The password is stored
// SecretBox-encrypted (is_secret) and decrypted here, in memory only.
const (
	mailKeyHost       = "mail.smtp.host"
	mailKeyPort       = "mail.smtp.port"
	mailKeyEncryption = "mail.smtp.encryption"
	mailKeyUsername   = "mail.smtp.username"
	mailKeyPassword   = "mail.smtp.password"
)

// MailInviteBaseURL reads the public origin invite links are built against.
// Empty means the operator has not configured one; callers skip the send.
const mailInviteBaseURLKey = "mail.invite.baseUrl"

// MailInviteBaseURL resolves the invite-link origin from sys_config.
func (c *Context) MailInviteBaseURL(ctx context.Context) string {
	value, err := c.Auth.ConfigValue(ctx, mailInviteBaseURLKey)
	if err != nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(value), "/")
}

// Send implements the platform mailer sender contract. ErrUnconfigured means
// "mail disabled or required keys missing" — a skip, not a delivery failure.
func (m *ConfigMailer) Send(ctx context.Context, msg mailer.Message) error {
	cfg, err := m.loadConfig(ctx)
	if err != nil {
		return err
	}
	return mailer.Send(ctx, cfg, msg)
}

// loadConfig assembles the engine config from sys_config. Every missing
// required key degrades to ErrUnconfigured so callers see one skip signal
// instead of distinguishing "off" from "half configured".
func (m *ConfigMailer) loadConfig(ctx context.Context) (mailer.Config, error) {
	var cfg mailer.Config
	read := func(key string) string {
		value, err := m.auth.ConfigValue(ctx, key)
		if err != nil {
			return ""
		}
		return value
	}
	cfg.Host = read(mailKeyHost)
	cfg.Username = read(mailKeyUsername)
	cfg.Encryption = read(mailKeyEncryption)
	cfg.From = mailer.SenderAddress(cfg.Host, cfg.Username)
	if cfg.Host == "" || cfg.From == "" {
		return cfg, mailer.ErrUnconfigured
	}

	if port := read(mailKeyPort); port != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(port))
		if err != nil {
			return cfg, fmt.Errorf("%w: mail.smtp.port is not numeric: %s", mailer.ErrInvalidConfig, port)
		}
		cfg.Port = parsed
	} else {
		cfg.Port = 465
	}

	// A masked value can only appear through a config write that kept the
	// stored secret; ConfigValue on the raw column never returns the mask.
	password := read(mailKeyPassword)
	if password != "" {
		plain, err := m.secrets.Decrypt(password)
		if err != nil {
			return cfg, fmt.Errorf("mailer: decrypt password: %w", err)
		}
		cfg.Password = plain
	}
	return cfg, nil
}

// SavedConfig exposes the persisted SMTP account so the test-mail handler can
// merge unsaved form values over it — notably when the password field still
// holds the masked placeholder. Future sends call loadConfig again, so a save
// immediately replaces the config used by every subsequent message.
func (m *ConfigMailer) SavedConfig(ctx context.Context) (mailer.Config, error) {
	return m.loadConfig(ctx)
}

// SendInviteMail delivers one invite link and records the outcome on the
// invite row. Fire-and-forget callers use this; the HTTP response must not
// wait on an SMTP server and a process restart mid-send leaves the invite
// "pending". A delivery failure never invalidates the invitation — the admin
// copies the link manually instead. An empty to address skips SMTP. The
// optional from address shows the inviter as the message sender.
func (appCtx *Context) SendInviteMail(inviteID, tenantID uint64, from, to, subject, body string) {
	_ = appCtx.SendInviteMailWithStatus(inviteID, tenantID, from, to, subject, body)
}

// SendInviteMailWithStatus is the reporting variant used when the caller must
// tell the operator what happened (platform tenant creation). The returned
// value is the status persisted on the invite row.
func (appCtx *Context) SendInviteMailWithStatus(inviteID, tenantID uint64, from, to, subject, body string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	to = strings.TrimSpace(to)
	if to == "" || appCtx.Mailer == nil {
		reason := "recipient is empty"
		if appCtx.Mailer == nil {
			reason = "mailer unavailable"
		}
		if err := appCtx.Tenants.MarkInviteDelivery(ctx, inviteID, store.InviteMailSkipped, ""); err != nil {
			logx.Errorf("invite %d mail skipped but status write failed: %v", inviteID, err)
		}
		appCtx.logMail(ctx, tenantID, store.MailSourceInvite, to, subject, mailLogContent(body), store.MailStatusSkipped, reason)
		return store.InviteMailSkipped
	}

	err := appCtx.Mailer.Send(ctx, mailer.Message{
		To:       to,
		From:     from,
		Subject:  subject,
		TextBody: body,
	})
	switch {
	case err == nil:
		if err := appCtx.Tenants.MarkInviteDelivery(ctx, inviteID, store.InviteMailSent, ""); err != nil {
			logx.Errorf("invite %d delivered but status write failed: %v", inviteID, err)
		}
		appCtx.logMail(ctx, tenantID, store.MailSourceInvite, to, subject, mailLogContent(body), store.MailStatusSent, "")
		return store.InviteMailSent
	case errors.Is(err, mailer.ErrUnconfigured):
		if err := appCtx.Tenants.MarkInviteDelivery(ctx, inviteID, store.InviteMailSkipped, ""); err != nil {
			logx.Errorf("invite %d mail skipped but status write failed: %v", inviteID, err)
		}
		appCtx.logMail(ctx, tenantID, store.MailSourceInvite, to, subject, mailLogContent(body), store.MailStatusSkipped, err.Error())
		return store.InviteMailSkipped
	default:
		if err := appCtx.Tenants.MarkInviteDelivery(ctx, inviteID, store.InviteMailFailed, err.Error()); err != nil {
			logx.Errorf("invite %d mail failed and status write also failed: %v", inviteID, err)
		}
		logx.Errorf("invite %d mail delivery failed: %v", inviteID, err)
		appCtx.logMail(ctx, tenantID, store.MailSourceInvite, to, subject, mailLogContent(body), store.MailStatusFailed, err.Error())
		return store.InviteMailFailed
	}
}

// logMail is best-effort: a logging failure must never change the delivery
// outcome the caller is about to report.
func (appCtx *Context) logMail(ctx context.Context, tenantID uint64, source, to, subject, content, status, message string) {
	if appCtx.Tenants == nil {
		return
	}
	if err := appCtx.Tenants.LogMail(ctx, store.MailLogInput{
		TenantID: tenantID, Source: source, Recipient: to, Subject: subject,
		Content: content, Status: status, Error: message,
	}); err != nil {
		logx.Errorf("record mail log (%s -> %s): %v", source, to, err)
	}
}

var mailLogTagRe = regexp.MustCompile(`<[^>]*>`)

// mailLogContent turns an HTML or plain-text body into a one-line preview for
// the audit list. Store truncates it further before writing.
func mailLogContent(body string) string {
	return strings.Join(strings.Fields(mailLogTagRe.ReplaceAllString(body, " ")), " ")
}
