package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dragz-admin/backend/internal/app"
	apierrors "dragz-admin/backend/internal/pkg/errors"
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
// the form. A masked password falls back to the saved secret; an absent port
// falls back to the saved one and then to implicit TLS's 465.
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
	if cfg.Password == "" || cfg.Password == "********" {
		cfg.Password = saved.Password
	}
	return cfg
}

// mailText renders one i18n key for the request language. The seed-language
// literal is the fallback for callers without a translator (unit tests).
func mailText(r *http.Request, key, fallback string, data map[string]any) string {
	value := localized(r, key, data)
	if value == key {
		return fallback
	}
	return value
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

		subject := mailText(r, "mail.test_subject", "邮件配置测试", nil)
		body := mailText(r, "mail.test_body", "这是一封来自 Dragz 管理后台的测试邮件。", map[string]any{
			"time": time.Now().Format("2006-01-02 15:04:05"),
		})

		msg := mailer.Message{To: to, Subject: subject, TextBody: body}
		var sendErr error
		if strings.TrimSpace(req.Host) == "" {
			// Callers that do not send form parameters still test the saved account.
			if ctx.Mailer == nil {
				sendErr = mailer.ErrUnconfigured
			} else {
				sendErr = ctx.Mailer.Send(r.Context(), msg)
			}
		} else {
			// The settings button sends the values currently on the form, so an
			// unsaved host/port/account change is exercised before saving.
			saved := mailer.Config{}
			if provider, ok := ctx.Mailer.(interface {
				SavedConfig(context.Context) (mailer.Config, error)
			}); ok {
				saved, _ = provider.SavedConfig(r.Context())
			}
			sendErr = mailer.Send(r.Context(), testMailConfig(req, saved), msg)
		}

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
			TenantID: 0, Source: store.MailSourceTest, Recipient: to,
			Subject: subject, Content: body, Status: status, Error: message,
		})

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
