package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/mailtemplate"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	pkgi18n "dragz-admin/backend/internal/pkg/i18n"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/internal/validation"
	"dragz-admin/backend/platform/mailer"
)

type testMailRequest struct {
	To         string `json:"to"`
	Host       string `json:"host"`
	Port       string `json:"port"`
	Encryption string `json:"encryption"`
	Username   string `json:"username"`
	Password   string `json:"password"`
}

// testMailConfig builds a throwaway SMTP account from the values currently on
// the form. An absent port falls back to the saved one and then to implicit
// TLS's 465; an empty password is used as-is.
func testMailConfig(req testMailRequest, saved mailer.Config) mailer.Config {
	cfg := mailer.Config{
		Host:       strings.TrimSpace(req.Host),
		Encryption: strings.TrimSpace(req.Encryption),
		Username:   strings.TrimSpace(req.Username),
		Password:   req.Password,
	}
	cfg.From = mailer.SenderAddress(cfg.Host, cfg.Username)
	if port := strings.TrimSpace(req.Port); port != "" {
		parsed, err := strconv.Atoi(port)
		if err != nil || parsed < 1 || parsed > 65535 {
			cfg.Port = -1 // Validate reports ErrInvalidConfig.
		} else {
			cfg.Port = parsed
		}
	}
	if cfg.Port == 0 {
		cfg.Port = saved.Port
	}
	if cfg.Port == 0 {
		cfg.Port = 465
	}
	return cfg
}

// testMailHandler sends one message through the current SMTP configuration.
// It reuses system:config:update: the only entry point is the mail settings
// form, and a separate permission would just add a button nobody grants.
func testMailHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req testMailRequest
		if !decode(w, r, &req) {
			return
		}
		to := strings.TrimSpace(req.To)
		if to == "" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.email_required")
			return
		}
		if err := validation.ValidateEmail(to); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.email_invalid")
			return
		}

		subject, htmlBody, body, lang := renderConfigTestMail(ctx, r)

		msg := mailer.Message{To: to, Subject: subject, TextBody: body, HTMLBody: htmlBody}
		var sendErr error
		var ref app.MailConfigRef
		// The attempt start time, not the log-write time (099).
		sentAt := time.Now()
		if strings.TrimSpace(req.Host) == "" {
			// Callers that do not send form parameters still test the saved account.
			if ctx.Mailer == nil {
				sendErr = mailer.ErrUnconfigured
			} else {
				ref, sendErr = app.SendTrackedMail(r.Context(), ctx.Mailer, msg)
			}
		} else {
			// The settings button sends the values currently on the form, so an
			// unsaved host/port/account change is exercised before saving. The
			// config is a throwaway, so the log row has no account reference.
			saved := mailer.Config{}
			if provider, ok := ctx.Mailer.(interface {
				SavedConfig(context.Context) (mailer.Config, error)
			}); ok {
				saved, _ = provider.SavedConfig(r.Context())
			}
			sendErr = mailer.Send(r.Context(), testMailConfig(req, saved), msg)
		}

		logMailSendResult(ctx, r, ref, sentAt, to, subject, body, sendErr, mailtemplate.CodeMailConfigTest, lang)
		writeMailSendResult(w, r, sendErr)
	}
}

// testMailConfigHandler tests one saved SMTP account by id. Unlike the legacy
// form-based endpoint it never accepts a password from the request, and the
// recipient is the account's own sender address (发件邮箱, falling back to the
// username-derived sender) so no separate test recipient is needed.
func testMailConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_id_invalid")
			return
		}
		config, err := ctx.Auth.MailConfigByID(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_config_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_config_load_failed")
			return
		}
		// Only an enabled account may be used for delivery — including the
		// per-account test button, not just the default sender.
		if !config.Enabled {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_config_disabled")
			return
		}
		provider, ok := ctx.Mailer.(interface {
			ConfigFromStore(store.MailConfig) (mailer.Config, error)
		})
		if !ok {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_config_load_failed")
			return
		}
		cfg, err := provider.ConfigFromStore(config)
		if err != nil {
			writeMailSendResult(w, r, err)
			return
		}
		to := strings.TrimSpace(cfg.From)
		if validation.ValidateEmail(to) != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_config_invalid")
			return
		}

		subject, htmlBody, body, lang := renderConfigTestMail(ctx, r)
		sentAt := time.Now()
		sendErr := mailer.Send(r.Context(), cfg, mailer.Message{To: to, Subject: subject, TextBody: body, HTMLBody: htmlBody})
		logMailSendResult(ctx, r, app.MailConfigRef{ID: config.ID, Name: config.Name}, sentAt, to, subject, body, sendErr, mailtemplate.CodeMailConfigTest, lang)
		writeMailSendResult(w, r, sendErr)
	}
}

// renderConfigTestMail builds the test message from the mail_config_test
// registry template — the single source of truth for its content. The
// template is not editable, so no override row is ever consulted.
func renderConfigTestMail(ctx *app.Context, r *http.Request) (subject, htmlBody, textBody, lang string) {
	lang = pkgi18n.Lang(r)
	vars := map[string]string{"sent_at": time.Now().Format("2006-01-02 15:04:05")}
	if ctx.Auth != nil {
		vars["site_name"] = mailSiteName(r.Context(), ctx.Auth, lang)
	}
	subject, htmlBody, textBody, err := mailtemplate.RenderCode(mailtemplate.CodeMailConfigTest, lang, nil, vars)
	if err != nil {
		// Unreachable for a registered code; degrade instead of failing the test.
		subject, htmlBody, textBody = "邮件配置测试", "", "这是一封来自 Dragz 管理后台的测试邮件。"
	}
	return subject, htmlBody, textBody, mailtemplate.NormalizeLang(lang)
}

// logMailSendResult writes the audit row for a test send. ref is the
// sys_mail_config account the message used; an empty ref means a throwaway
// form config or nothing configured. sentAt is the send-attempt start time.
func logMailSendResult(ctx *app.Context, r *http.Request, ref app.MailConfigRef, sentAt time.Time, to, subject, body string, sendErr error, templateCode, templateLang string) {
	status, message := store.MailStatusSent, ""
	switch {
	case sendErr == nil:
	case errors.Is(sendErr, mailer.ErrUnconfigured):
		status, message = store.MailStatusSkipped, sendErr.Error()
	default:
		status, message = store.MailStatusFailed, sendErr.Error()
	}
	// Best-effort: the log row must not mask the delivery result.
	_ = ctx.Tenants.LogMail(r.Context(), store.MailLogInput{
		TenantID: 0, MailConfigID: ref.ID, MailConfigName: ref.Name, Source: store.MailSourceTest, Recipient: to,
		Subject: subject, Content: body, Status: status, Error: message, SentAt: &sentAt,
		TemplateCode: templateCode, TemplateLang: templateLang,
	})
}

func writeMailSendResult(w http.ResponseWriter, r *http.Request, sendErr error) {
	switch {
	case sendErr == nil:
		ok(w, r, map[string]bool{"success": true})
	case errors.Is(sendErr, mailer.ErrUnconfigured):
		fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_not_configured")
	case errors.Is(sendErr, mailer.ErrInvalidConfig):
		fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_config_invalid")
	default:
		fail(w, r, http.StatusBadGateway, apierrors.CodeInternal, "errors.mail_send_failed")
	}
}

func listMailLogsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		items, total, err := ctx.Tenants.ListMailLogs(r.Context(), store.MailLogFilter{
			Keyword: query.Get("keyword"), Status: query.Get("status"),
			Page: page, PageSize: pageSize, AllTenants: platformCaller(r, ctx),
		})
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_log_list_failed")
			return
		}
		ok(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}
