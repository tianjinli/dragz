package httpapi

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"math/big"
	"net/http"
	"strconv"
	"strings"

	"dragz-admin/backend/internal/app"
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
	subject := mailText(r, "mail.verify_subject", "邮箱验证码", nil)
	textBody := mailText(r, "mail.verify_body",
		fmt.Sprintf("请输入以下验证码来验证你的邮箱。\n\n验证码\n%s\n\n该验证码 %d 分钟内有效。如果并未申请验证码，你可以忽略这封邮件。", code, minutes),
		map[string]any{"Code": code, "Minutes": minutes},
	)
	htmlBody := verificationCodeHTML(
		htmlLangTag(pkgi18n.Lang(r)),
		mailText(r, "mail.verify_instruction", "请输入以下验证码来验证你的邮箱。", nil),
		mailText(r, "mail.verify_code_label", "验证码", nil),
		code,
		mailText(r, "mail.verify_disclaimer",
			fmt.Sprintf("该验证码 %d 分钟内有效。如果并未申请验证码，你可以忽略这封邮件。", minutes),
			map[string]any{"Minutes": minutes},
		),
	)
	tenantID, _ := ctxkey.TenantIDFrom(r.Context())
	err := ctx.Mailer.Send(r.Context(), mailer.Message{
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
			TenantID: tenantID, Source: store.MailSourceVerify, Recipient: to, Subject: subject,
			Content: maskVerifyCodeInText(textBody, code), Status: status, Error: message,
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

// verificationCodeHTML mirrors the Meta-style verification mail: instruction,
// code label, light-gray code box, then a short disclaimer.
func verificationCodeHTML(lang, instruction, codeLabel, code, disclaimer string) string {
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="%s">
<body style="margin:0;padding:0;background:#ffffff;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif;color:#1c1e21;">
  <div style="max-width:520px;margin:0 auto;padding:24px 16px;font-size:15px;line-height:1.6;">
    <p style="margin:0 0 20px;color:#1c1e21;">%s</p>
    <p style="margin:0 0 8px;color:#65676b;font-size:13px;">%s</p>
    <div style="display:inline-block;padding:14px 18px;background:#f0f2f5;border-radius:8px;font-size:28px;font-weight:600;letter-spacing:0.12em;line-height:1.2;color:#1c1e21;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;">%s</div>
    <p style="margin:20px 0 0;color:#1c1e21;">%s</p>
  </div>
</body>
</html>`, html.EscapeString(lang), html.EscapeString(instruction), html.EscapeString(codeLabel), html.EscapeString(code), html.EscapeString(disclaimer))
}

// htmlLangTag maps a resolved language code to the mail document's lang
// attribute; the source language renders as the regional tag the admin UI uses.
func htmlLangTag(lang string) string {
	if lang == pkgi18n.SourceLanguage {
		return "zh-CN"
	}
	return lang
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
