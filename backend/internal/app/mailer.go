package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/mailer"
)

// ConfigMailer is the system-level mail sender. It reads the default enabled
// sys_mail_config row on every send, so an operator edits the SMTP account in
// 配置管理 → 邮件配置 and the next message uses it — no restart, no cache to
// invalidate. The sender address is derived from the account, so it is not a
// separate field. Unlike the notify plugin it exists independently of the
// plugin runtime: core features such as tenant invitations depend on it.
type ConfigMailer struct {
	auth    *store.AuthRepository
	secrets *security.SecretBox
}

// NewConfigMailer builds the sender; both dependencies are always present in
// NewContext, so the result is never nil.
func NewConfigMailer(auth *store.AuthRepository, secrets *security.SecretBox) *ConfigMailer {
	return &ConfigMailer{auth: auth, secrets: secrets}
}

// MailConfigRef identifies the persisted account a message went through. The
// name is snapshotted into the audit row so history survives account deletion.
type MailConfigRef struct {
	ID   uint64
	Name string
}

// MailConfigTracker is implemented by senders that can report which persisted
// sys_mail_config account a message went through. Senders without a persisted
// account (test stubs) are not required to implement it; their log rows record
// mail_config_id 0 and an empty name.
type MailConfigTracker interface {
	SendTracked(ctx context.Context, msg mailer.Message) (MailConfigRef, error)
}

// SendTrackedMail sends through sender and reports the sys_mail_config account
// the message used. It is the single path every mail-log writer takes, so the
// log and the actual send always agree on the account.
func SendTrackedMail(ctx context.Context, sender mailer.Sender, msg mailer.Message) (MailConfigRef, error) {
	if tracker, ok := sender.(MailConfigTracker); ok {
		return tracker.SendTracked(ctx, msg)
	}
	return MailConfigRef{}, sender.Send(ctx, msg)
}

// Send implements the platform mailer sender contract. ErrUnconfigured means
// "mail disabled or required keys missing" — a skip, not a delivery failure.
func (m *ConfigMailer) Send(ctx context.Context, msg mailer.Message) error {
	_, err := m.SendTracked(ctx, msg)
	return err
}

// Configured reports whether a usable default SMTP account exists. It runs the
// same load+validate path SendTracked uses, exposed so handlers can refuse
// mail-only actions before creating codes, invites or other side effects.
func (m *ConfigMailer) Configured(ctx context.Context) bool {
	_, err := m.SavedConfig(ctx)
	return err == nil
}

// mailConfigChecker is implemented by senders backed by a persisted default
// account (ConfigMailer). Senders that only implement Send (test stubs) are
// treated as usable so the gate does not block them.
type mailConfigChecker interface {
	Configured(ctx context.Context) bool
}

// MailConfigured reports whether outbound mail has a usable default account.
// Handlers that only exist to send mail (verification codes, invite emails,
// template tests) check it up front so an unconfigured deployment refuses the
// action instead of creating state and skipping delivery.
func (appCtx *Context) MailConfigured(ctx context.Context) bool {
	if appCtx == nil || appCtx.Mailer == nil {
		return false
	}
	if checker, ok := appCtx.Mailer.(mailConfigChecker); ok {
		return checker.Configured(ctx)
	}
	return true
}

// SendTracked is Send plus the account the message used. The reference is
// returned even when delivery fails — only a load failure (ErrUnconfigured)
// has no account behind it and reports an empty reference.
func (m *ConfigMailer) SendTracked(ctx context.Context, msg mailer.Message) (MailConfigRef, error) {
	config, err := m.loadConfigRow(ctx)
	if err != nil {
		return MailConfigRef{}, err
	}
	cfg, err := m.ConfigFromStore(config)
	if err != nil {
		return MailConfigRef{}, err
	}
	ref := MailConfigRef{ID: config.ID, Name: config.Name}
	return ref, mailer.Send(ctx, cfg, msg)
}

// loadConfigRow loads the default enabled entity. A missing or incomplete row
// degrades to ErrUnconfigured so callers see one skip signal instead of
// distinguishing "off" from "half configured".
func (m *ConfigMailer) loadConfigRow(ctx context.Context) (store.MailConfig, error) {
	config, err := m.auth.DefaultMailConfig(ctx)
	if err != nil {
		return store.MailConfig{}, mailer.ErrUnconfigured
	}
	return config, nil
}

// ConfigFromStore converts one persisted SMTP account into an engine config.
// The password ciphertext never leaves this method in plaintext; the HTTP
// test-send handler reuses it so saved and live sends use identical settings.
func (m *ConfigMailer) ConfigFromStore(config store.MailConfig) (mailer.Config, error) {
	cfg := mailer.Config{
		Host: strings.TrimSpace(config.SmtpHost), Port: config.SmtpPort,
		Username: strings.TrimSpace(config.Username), Encryption: config.Encryption,
	}
	// 发件邮箱 overrides the username-derived sender when set; 发件人 becomes
	// the display name in the From header. Empty values keep the old behavior.
	if from := strings.TrimSpace(config.SenderEmail); from != "" {
		cfg.From = from
	} else {
		cfg.From = mailer.SenderAddress(cfg.Host, cfg.Username)
	}
	cfg.FromName = strings.TrimSpace(config.SenderName)
	if cfg.Host == "" || cfg.From == "" {
		return cfg, mailer.ErrUnconfigured
	}
	if config.Password != "" {
		plain, err := m.secrets.Decrypt(config.Password)
		if err != nil {
			return cfg, fmt.Errorf("mailer: decrypt password: %w", err)
		}
		cfg.Password = plain
	}
	return cfg, nil
}

// SavedConfig exposes the persisted default SMTP account so the legacy
// form-based test-mail handler can fall back on its port and password. Future
// sends call loadConfigRow again, so a save immediately replaces the sender.
func (m *ConfigMailer) SavedConfig(ctx context.Context) (mailer.Config, error) {
	config, err := m.loadConfigRow(ctx)
	if err != nil {
		return mailer.Config{}, err
	}
	return m.ConfigFromStore(config)
}

// SendInviteMail delivers one invite link and records the outcome on the
// invite row. Fire-and-forget callers use this; the HTTP response must not
// wait on an SMTP server and a process restart mid-send leaves the invite
// "pending". A delivery failure never invalidates the invitation — the admin
// copies the link manually instead. An empty to address skips SMTP. The
// optional from address shows the inviter as the message sender.
func (appCtx *Context) SendInviteMail(inviteID, tenantID uint64, from, to, subject, textBody, htmlBody, templateCode, templateLang string) {
	_ = appCtx.SendInviteMailWithStatus(inviteID, tenantID, from, to, subject, textBody, htmlBody, templateCode, templateLang)
}

// SendInviteMailWithStatus is the reporting variant used when the caller must
// tell the operator what happened (platform tenant creation). The returned
// value is the status persisted on the invite row. HTMLBody wins at render
// time when both bodies are present (see mailer.Message); the mail-log preview
// keeps using the text body so it stays a plain one-liner.
func (appCtx *Context) SendInviteMailWithStatus(inviteID, tenantID uint64, from, to, subject, textBody, htmlBody, templateCode, templateLang string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	// The attempt start time, not the log-write time: the SMTP conversation
	// can take seconds and the audit page shows when delivery began.
	sentAt := time.Now()

	// The log preview prefers the plain text body; fall back to the HTML one
	// (mailLogContent strips tags) when the caller only supplied HTML.
	logBody := strings.TrimSpace(textBody)
	if logBody == "" {
		logBody = htmlBody
	}

	to = strings.TrimSpace(to)
	if to == "" || appCtx.Mailer == nil {
		reason := "recipient is empty"
		if appCtx.Mailer == nil {
			reason = "mailer unavailable"
		}
		if err := appCtx.Tenants.MarkInviteDelivery(ctx, inviteID, store.InviteMailSkipped, ""); err != nil {
			logx.Errorf("invite %d mail skipped but status write failed: %v", inviteID, err)
		}
		appCtx.logMail(ctx, tenantID, MailConfigRef{}, &sentAt, store.MailSourceInvite, templateCode, templateLang, to, subject, mailLogContent(logBody), store.MailStatusSkipped, reason)
		return store.InviteMailSkipped
	}

	ref, err := SendTrackedMail(ctx, appCtx.Mailer, mailer.Message{
		To:       to,
		From:     from,
		Subject:  subject,
		TextBody: textBody,
		HTMLBody: htmlBody,
	})
	switch {
	case err == nil:
		if err := appCtx.Tenants.MarkInviteDelivery(ctx, inviteID, store.InviteMailSent, ""); err != nil {
			logx.Errorf("invite %d delivered but status write failed: %v", inviteID, err)
		}
		appCtx.logMail(ctx, tenantID, ref, &sentAt, store.MailSourceInvite, templateCode, templateLang, to, subject, mailLogContent(logBody), store.MailStatusSent, "")
		return store.InviteMailSent
	case errors.Is(err, mailer.ErrUnconfigured):
		if err := appCtx.Tenants.MarkInviteDelivery(ctx, inviteID, store.InviteMailSkipped, ""); err != nil {
			logx.Errorf("invite %d mail skipped but status write failed: %v", inviteID, err)
		}
		appCtx.logMail(ctx, tenantID, ref, &sentAt, store.MailSourceInvite, templateCode, templateLang, to, subject, mailLogContent(logBody), store.MailStatusSkipped, err.Error())
		return store.InviteMailSkipped
	default:
		if err := appCtx.Tenants.MarkInviteDelivery(ctx, inviteID, store.InviteMailFailed, err.Error()); err != nil {
			logx.Errorf("invite %d mail failed and status write also failed: %v", inviteID, err)
		}
		logx.Errorf("invite %d mail delivery failed: %v", inviteID, err)
		appCtx.logMail(ctx, tenantID, ref, &sentAt, store.MailSourceInvite, templateCode, templateLang, to, subject, mailLogContent(logBody), store.MailStatusFailed, err.Error())
		return store.InviteMailFailed
	}
}

// logMail is best-effort: a logging failure must never change the delivery
// outcome the caller is about to report. ref is the sys_mail_config account
// the message used (empty when none — see MailLogInput); sentAt is the attempt
// start time (nil for legacy writers).
func (appCtx *Context) logMail(ctx context.Context, tenantID uint64, ref MailConfigRef, sentAt *time.Time, source, templateCode, templateLang, to, subject, content, status, message string) {
	if appCtx.Tenants == nil {
		return
	}
	if err := appCtx.Tenants.LogMail(ctx, store.MailLogInput{
		TenantID: tenantID, MailConfigID: ref.ID, MailConfigName: ref.Name,
		Source: source, Recipient: to, Subject: subject, Content: content,
		Status: status, Error: message, SentAt: sentAt,
		TemplateCode: templateCode, TemplateLang: templateLang,
	}); err != nil {
		logx.Errorf("record mail log (%s -> %s): %v", source, to, err)
	}
}

var (
	mailLogTagRe = regexp.MustCompile(`<[^>]*>`)
	// An invite link carries a one-time acceptance token. Mail rows are
	// readable by tenant admins, so the token must never be persisted — just
	// as verify-code mail already masks its OTP before calling LogMail.
	inviteTokenRe = regexp.MustCompile(`(/auth/invite/)[A-Za-z0-9_-]+`)
)

// mailLogContent turns an HTML or plain-text body into a one-line preview for
// the audit list. Store truncates it further before writing. The invite link
// keeps its shape (so the log still says which kind of mail went out) but its
// token is replaced with a mask.
func mailLogContent(body string) string {
	text := inviteTokenRe.ReplaceAllString(mailLogTagRe.ReplaceAllString(body, " "), "${1}****")
	return strings.TrimSpace(strings.Join(strings.Fields(text), " "))
}
