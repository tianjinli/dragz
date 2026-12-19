package httpapi

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/mailtemplate"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	pkgi18n "dragz-admin/backend/internal/pkg/i18n"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/internal/validation"
	"dragz-admin/backend/platform/mailer"
)

const (
	contactCodeTTLSeconds      = 600
	contactCodeCooldownSeconds = 60
	contactCodeRedisPrefix     = "contact:verify:"
	contactCooldownRedisPrefix = "contact:cooldown:"
)

type sendContactCodeRequest struct {
	Channel string `json:"channel"` // email | mobile
	Target  string `json:"target"`
}

type updateEmailRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
}

type updateMobileRequest struct {
	Mobile string `json:"mobile"`
	Code   string `json:"code"`
}

func sendContactCodeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		var req sendContactCodeRequest
		if !decode(w, r, &req) {
			return
		}
		channel := strings.ToLower(strings.TrimSpace(req.Channel))
		target := strings.TrimSpace(req.Target)
		switch channel {
		case "email":
			if validation.ValidateEmail(target) != nil {
				fail(w, r, http.StatusBadRequest, 40001, "errors.email_invalid")
				return
			}
		case "mobile":
			// SMS is not wired yet; self-service mobile changes are admin-only.
			fail(w, r, http.StatusNotImplemented, 50100, "errors.contact_mobile_unsupported")
			return
		default:
			fail(w, r, http.StatusBadRequest, 40001, "errors.contact_channel_invalid")
			return
		}
		current, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.user_not_found")
			return
		}
		if strings.EqualFold(target, current.Email) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.contact_unchanged")
			return
		}
		if err := assertContactAvailable(r.Context(), ctx, userID, "email", target); err != nil {
			writeContactConflict(w, r, "email", err)
			return
		}
		// Refuse before generating a code or starting the resend cooldown: an
		// unconfigured deployment cannot deliver the code, and leaving a
		// cooldown behind would block the user after mail is configured.
		if !ctx.MailConfigured(r.Context()) {
			fail(w, r, http.StatusServiceUnavailable, 50300, "errors.mail_unconfigured")
			return
		}
		if ctx.Cache == nil {
			fail(w, r, http.StatusServiceUnavailable, 50300, "errors.cache_unavailable")
			return
		}
		cooldownKey := contactCooldownRedisPrefix + strconv.FormatUint(userID, 10) + ":email"
		if okCooldown, _ := ctx.Cache.ExistsCtx(r.Context(), cooldownKey); okCooldown {
			fail(w, r, http.StatusTooManyRequests, apierrors.CodeRateLimited, "errors.contact_code_cooldown")
			return
		}
		code, err := randomDigits(6)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		codeKey := contactCodeKey(userID, "email", target)
		if err := ctx.Cache.SetexCtx(r.Context(), codeKey, code, contactCodeTTLSeconds); err != nil {
			fail(w, r, http.StatusServiceUnavailable, 50300, "errors.cache_unavailable")
			return
		}
		_ = ctx.Cache.SetexCtx(r.Context(), cooldownKey, "1", contactCodeCooldownSeconds)
		if err := deliverEmailVerifyCode(r, ctx, target, code); err != nil {
			_, _ = ctx.Cache.DelCtx(r.Context(), codeKey)
			_, _ = ctx.Cache.DelCtx(r.Context(), cooldownKey)
			if errors.Is(err, mailer.ErrUnconfigured) {
				fail(w, r, http.StatusServiceUnavailable, 50300, "errors.mail_unconfigured")
				return
			}
			fail(w, r, http.StatusBadGateway, 50200, "errors.contact_code_send_failed")
			return
		}
		ok(w, r, map[string]any{"success": true, "expiresIn": contactCodeTTLSeconds})
	}
}

func updateEmailHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		var req updateEmailRequest
		if !decode(w, r, &req) {
			return
		}
		email := strings.TrimSpace(req.Email)
		if email != "" && validation.ValidateEmail(email) != nil {
			fail(w, r, http.StatusBadRequest, 40001, "errors.email_invalid")
			return
		}
		current, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.user_not_found")
			return
		}
		if !consumeContactCode(w, r, ctx, userID, "email", email, req.Code) {
			return
		}
		if email != "" {
			if err := assertContactAvailable(r.Context(), ctx, userID, "email", email); err != nil {
				writeContactConflict(w, r, "email", err)
				return
			}
		}
		annotateAuditChange(r, "change_email", "user", strconv.FormatUint(userID, 10), current.Username,
			map[string]string{"email": current.Email},
			map[string]string{"email": email},
		)
		if err := ctx.Auth.UpdateSelfEmail(r.Context(), userID, email); err != nil {
			if errors.Is(err, store.ErrDuplicateEntry) {
				writeContactConflict(w, r, "email", err)
				return
			}
			fail(w, r, http.StatusNotFound, 40401, "errors.user_not_found")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func updateMobileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Kept as a stub so older clients get a clear answer instead of 404.
		fail(w, r, http.StatusNotImplemented, 50100, "errors.contact_mobile_unsupported")
	}
}

func contactCodeKey(userID uint64, channel, target string) string {
	return contactCodeRedisPrefix + strconv.FormatUint(userID, 10) + ":" + channel + ":" + strings.ToLower(target)
}

func consumeContactCode(w http.ResponseWriter, r *http.Request, ctx *app.Context, userID uint64, channel, target, code string) bool {
	code = strings.TrimSpace(code)
	if code == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.contact_code_required")
		return false
	}
	if ctx.Cache == nil {
		fail(w, r, http.StatusServiceUnavailable, 50300, "errors.cache_unavailable")
		return false
	}
	key := contactCodeKey(userID, channel, target)
	stored, err := ctx.Cache.GetCtx(r.Context(), key)
	if err != nil || stored == "" || stored != code {
		fail(w, r, http.StatusBadRequest, 40001, "errors.contact_code_invalid")
		return false
	}
	_, _ = ctx.Cache.DelCtx(r.Context(), key)
	return true
}

func assertContactAvailable(ctx context.Context, appCtx *app.Context, userID uint64, channel, target string) error {
	switch channel {
	case "email":
		id, err := appCtx.Auth.FindActiveUserIDByEmail(ctx, target)
		if err == nil && id != userID {
			return store.ErrDuplicateEntry
		}
		if err != nil && !isNoRows(err) {
			return err
		}
	case "mobile":
		id, err := appCtx.Auth.FindActiveUserIDByMobile(ctx, target)
		if err == nil && id != userID {
			return store.ErrDuplicateEntry
		}
		if err != nil && !isNoRows(err) {
			return err
		}
	}
	return nil
}

func writeContactConflict(w http.ResponseWriter, r *http.Request, channel string, err error) {
	if err != nil && !errors.Is(err, store.ErrDuplicateEntry) {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
		return
	}
	if channel == "mobile" {
		fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.mobile_exists")
		return
	}
	fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.email_exists")
}

func deliverEmailVerifyCode(r *http.Request, ctx *app.Context, to, code string) error {
	if ctx.Mailer == nil {
		return mailer.ErrUnconfigured
	}
	minutes := contactCodeTTLSeconds / 60
	lang := pkgi18n.Lang(r)
	def, override, enabled := loadMailTemplate(r.Context(), ctx.Auth, mailtemplate.CodeEmailChange, lang)
	if !enabled {
		// DisableLocked prevents turning this off from the UI; if a row was
		// flipped in the database anyway, fall back to the built-in defaults
		// rather than breaking the security flow.
		override = nil
	}
	subject, htmlBody, textBody, renderErr := mailtemplate.Render(lang, def, override, map[string]string{
		"site_name":      mailSiteName(r.Context(), ctx.Auth, lang),
		"code":           code,
		"expire_minutes": strconv.Itoa(minutes),
	})
	if renderErr != nil {
		return renderErr
	}
	tenantID, _ := ctxkey.TenantIDFrom(r.Context())
	sentAt := time.Now()
	ref, err := app.SendTrackedMail(r.Context(), ctx.Mailer, mailer.Message{
		To: to, Subject: subject, TextBody: textBody, HTMLBody: htmlBody,
	})
	status := store.MailStatusSent
	message := ""
	if err != nil {
		status = store.MailStatusFailed
		message = err.Error()
		if errors.Is(err, mailer.ErrUnconfigured) {
			status = store.MailStatusSkipped
		}
	}
	if ctx.Tenants != nil {
		// Mail logs are readable by operators; never persist the live OTP.
		_ = ctx.Tenants.LogMail(r.Context(), store.MailLogInput{
			TenantID: tenantID, MailConfigID: ref.ID, MailConfigName: ref.Name, Source: store.MailSourceVerify,
			Recipient: to, Subject: subject,
			Content: maskVerifyCodeInText(textBody, code), Status: status, Error: message,
			SentAt: &sentAt, TemplateCode: def.Code, TemplateLang: mailtemplate.NormalizeLang(lang),
		})
	}
	return err
}

// maskVerifyCodeInText replaces every occurrence of the live OTP with a
// same-length mask so mail-log previews stay useful without leaking the code.
func maskVerifyCodeInText(body, code string) string {
	code = strings.TrimSpace(code)
	if code == "" || !strings.Contains(body, code) {
		return body
	}
	return strings.ReplaceAll(body, code, strings.Repeat("*", len([]rune(code))))
}

func randomDigits(n int) (string, error) {
	var b strings.Builder
	b.Grow(n)
	for i := 0; i < n; i++ {
		v, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		b.WriteByte(byte('0' + v.Int64()))
	}
	return b.String(), nil
}

func isNoRows(err error) bool {
	return errors.Is(err, sql.ErrNoRows) || errors.Is(err, store.ErrNotFound)
}
