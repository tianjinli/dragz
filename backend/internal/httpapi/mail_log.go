package httpapi

import (
	"errors"
	"net/http"
	"time"

	"dragz-admin/backend/internal/app"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/mailer"
)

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
