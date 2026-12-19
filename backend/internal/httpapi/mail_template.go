package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sort"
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

// mailTemplateItem is one row of the 邮件模板 list: the code-defined template
// merged with its database state.
type mailTemplateItem struct {
	Code          string                  `json:"code"`
	Name          string                  `json:"name"`
	Category      string                  `json:"category"`
	DisableLocked bool                    `json:"disableLocked"`
	Enabled       bool                    `json:"enabled"`
	Langs         []string                `json:"langs"`
	Overridden    bool                    `json:"overridden"`
	UpdatedAt     *time.Time              `json:"updatedAt"`
	Variables     []mailtemplate.Variable `json:"variables"`
}

type mailTemplateContentResponse struct {
	Code               string                  `json:"code"`
	Lang               string                  `json:"lang"`
	Subject            string                  `json:"subject"`
	Content            string                  `json:"content"`
	TextContent        string                  `json:"textContent"`
	Overridden         bool                    `json:"overridden"`
	DefaultSubject     string                  `json:"defaultSubject"`
	DefaultContent     string                  `json:"defaultContent"`
	DefaultTextContent string                  `json:"defaultTextContent"`
	Variables          []mailtemplate.Variable `json:"variables"`
}

type saveMailTemplateContentRequest struct {
	Lang        string `json:"lang"`
	Subject     string `json:"subject"`
	Content     string `json:"content"`
	TextContent string `json:"textContent"`
}

type mailTemplateLangRequest struct {
	Lang string `json:"lang"`
}

type mailTemplateTestRequest struct {
	To   string `json:"to"`
	Lang string `json:"lang"`
}

type mailTemplatePreviewResponse struct {
	Code     string `json:"code"`
	Lang     string `json:"lang"`
	Subject  string `json:"subject"`
	HTMLBody string `json:"htmlBody"`
	TextBody string `json:"textBody"`
}

// mailSiteName resolves {{site_name}} from the site settings; an absent value
// falls back to the built-in brand for the requested language.
func mailSiteName(ctx context.Context, auth *store.AuthRepository, lang string) string {
	if auth != nil {
		if value, err := auth.EffectiveConfigValue(ctx, "system.companyName"); err == nil && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return mailtemplate.DefaultSiteName(lang)
}

// loadMailTemplate reads the enabled flag and the language override for one
// template. Any store failure degrades to "enabled, code default" so security
// mail (verification codes) never stops because of template data problems.
func loadMailTemplate(ctx context.Context, auth *store.AuthRepository, code, lang string) (mailtemplate.Definition, *mailtemplate.Content, bool) {
	def, ok := mailtemplate.Get(code)
	if !ok {
		return mailtemplate.Definition{}, nil, false
	}
	enabled := true
	var override *mailtemplate.Content
	if auth != nil {
		if row, err := auth.MailTemplateByCode(ctx, code); err == nil {
			enabled = row.Enabled
		}
		if contents, err := auth.MailTemplateContentsByCode(ctx, code); err == nil {
			if c, found := contents[mailtemplate.NormalizeLang(lang)]; found {
				override = &mailtemplate.Content{
					Subject: c.Subject, Content: c.Content, TextContent: c.TextContent,
				}
			}
		}
	}
	return def, override, enabled
}

func listMailTemplatesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := ctx.Auth.ListMailTemplates(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_template_list_failed")
			return
		}
		byCode := make(map[string]store.MailTemplate, len(rows))
		for _, row := range rows {
			byCode[row.Code] = row
		}
		// One query for every override row; grouped per template below.
		contentRows, err := ctx.Auth.MailTemplateContentRows(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_template_list_failed")
			return
		}
		contentsByCode := make(map[string][]store.MailTemplateContentRow, len(rows))
		for _, row := range contentRows {
			contentsByCode[row.Code] = append(contentsByCode[row.Code], row)
		}
		lang := pkgi18n.Lang(r)
		defs := mailtemplate.All()
		items := make([]mailTemplateItem, 0, len(defs))
		for _, def := range defs {
			row, exists := byCode[def.Code]
			enabled := true
			var updatedAt *time.Time
			if exists {
				enabled = row.Enabled
				stamp := row.UpdatedAt
				updatedAt = &stamp
			}
			contents := contentsByCode[def.Code]
			langs := make([]string, 0, len(contents))
			for _, content := range contents {
				langs = append(langs, content.Lang)
				if updatedAt == nil || content.UpdatedAt.After(*updatedAt) {
					stamp := content.UpdatedAt
					updatedAt = &stamp
				}
			}
			sort.Strings(langs)
			items = append(items, mailTemplateItem{
				Code:          def.Code,
				Name:          def.Name(lang),
				Category:      def.Category,
				DisableLocked: def.DisableLocked,
				Enabled:       enabled,
				Langs:         langs,
				Overridden:    len(langs) > 0,
				UpdatedAt:     updatedAt,
				Variables:     def.Variables,
			})
		}
		ok(w, r, items)
	}
}

func getMailTemplateContentHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := mailtemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_template_not_found")
			return
		}
		lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
		if lang == "" {
			lang = mailtemplate.NormalizeLang(pkgi18n.Lang(r))
		}
		if lang != "zh" && lang != "en" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_template_lang_invalid")
			return
		}
		contents, err := ctx.Auth.MailTemplateContentsByCode(r.Context(), code)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_template_load_failed")
			return
		}
		var override *mailtemplate.Content
		overridden := false
		if c, found := contents[lang]; found {
			override = &mailtemplate.Content{Subject: c.Subject, Content: c.Content, TextContent: c.TextContent}
			overridden = true
		}
		effective := mailtemplate.Merge(def, lang, override)
		// Defaults resolve through the same merge as the effective content, so
		// a language without its own code default falls back to zh here too.
		defaults := mailtemplate.Merge(def, lang, nil)
		ok(w, r, mailTemplateContentResponse{
			Code:               def.Code,
			Lang:               lang,
			Subject:            effective.Subject,
			Content:            effective.Content,
			TextContent:        effective.TextContent,
			Overridden:         overridden,
			DefaultSubject:     defaults.Subject,
			DefaultContent:     defaults.Content,
			DefaultTextContent: defaults.TextContent,
			Variables:          def.Variables,
		})
	}
}

func saveMailTemplateContentHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := mailtemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_template_not_found")
			return
		}
		var req saveMailTemplateContentRequest
		if !decode(w, r, &req) {
			return
		}
		lang := strings.ToLower(strings.TrimSpace(req.Lang))
		subject := strings.TrimSpace(req.Subject)
		content := mailtemplate.Sanitize(req.Content)
		if err := mailtemplate.ValidateOverride(lang, subject, content); err != nil {
			switch {
			case errors.Is(err, mailtemplate.ErrUnsupportedLang):
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_template_lang_invalid")
			default:
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_template_content_invalid")
			}
			return
		}
		operatorID, _ := currentUserID(r.Context())
		// Only persist fields that actually differ from the code default, so a
		// save never snapshots the defaults into the override row. A draft that
		// matches the default in every field removes the row entirely.
		normalized := mailtemplate.NormalizeOverride(def, lang, mailtemplate.Content{
			Subject: subject, Content: content, TextContent: req.TextContent,
		})
		var err error
		if normalized.Subject == "" && normalized.Content == "" && normalized.TextContent == "" {
			err = ctx.Auth.DeleteMailTemplateContent(r.Context(), code, lang, operatorID)
		} else {
			err = ctx.Auth.SaveMailTemplateContent(
				r.Context(), code, lang, normalized.Subject, normalized.Content, normalized.TextContent, operatorID,
			)
		}
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_template_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_template_save_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func setMailTemplateEnabledHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := mailtemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_template_not_found")
			return
		}
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if !decode(w, r, &req) {
			return
		}
		if !req.Enabled && def.DisableLocked {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_template_disable_locked")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.SetMailTemplateEnabled(r.Context(), code, req.Enabled, operatorID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_template_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_template_save_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func resetMailTemplateHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		if _, exists := mailtemplate.Get(code); !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_template_not_found")
			return
		}
		var req mailTemplateLangRequest
		if r.Body != nil && r.ContentLength != 0 {
			if !decode(w, r, &req) {
				return
			}
		}
		// An empty lang resets every language; a given lang resets only it.
		lang := strings.ToLower(strings.TrimSpace(req.Lang))
		if lang != "" && lang != "zh" && lang != "en" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_template_lang_invalid")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.ResetMailTemplate(r.Context(), code, lang, operatorID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_template_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_template_save_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func previewMailTemplateHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := mailtemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_template_not_found")
			return
		}
		var req mailTemplateLangRequest
		if r.Body != nil && r.ContentLength != 0 {
			if !decode(w, r, &req) {
				return
			}
		}
		lang := strings.ToLower(strings.TrimSpace(req.Lang))
		if lang == "" {
			lang = mailtemplate.NormalizeLang(pkgi18n.Lang(r))
		}
		if lang != "zh" && lang != "en" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_template_lang_invalid")
			return
		}
		_, override, _ := loadMailTemplate(r.Context(), ctx.Auth, code, lang)
		vars := mailtemplate.MockVars(def, lang)
		vars["site_name"] = mailSiteName(r.Context(), ctx.Auth, lang)
		subject, htmlBody, textBody, err := mailtemplate.Render(lang, def, override, vars)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_template_render_failed")
			return
		}
		ok(w, r, mailTemplatePreviewResponse{
			Code: def.Code, Lang: lang, Subject: subject, HTMLBody: htmlBody, TextBody: textBody,
		})
	}
}

func testMailTemplateHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := mailtemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.mail_template_not_found")
			return
		}
		var req mailTemplateTestRequest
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
		lang := strings.ToLower(strings.TrimSpace(req.Lang))
		if lang == "" {
			lang = mailtemplate.NormalizeLang(pkgi18n.Lang(r))
		}
		if lang != "zh" && lang != "en" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_template_lang_invalid")
			return
		}
		// Test sending is a mail-only action: refuse up front when no usable
		// default account exists instead of rendering and failing at SMTP time.
		if !ctx.MailConfigured(r.Context()) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_not_configured")
			return
		}
		_, override, _ := loadMailTemplate(r.Context(), ctx.Auth, code, lang)
		vars := mailtemplate.MockVars(def, lang)
		vars["site_name"] = mailSiteName(r.Context(), ctx.Auth, lang)
		subject, htmlBody, textBody, err := mailtemplate.Render(lang, def, override, vars)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.mail_template_render_failed")
			return
		}
		msg := mailer.Message{To: to, Subject: subject, TextBody: textBody, HTMLBody: htmlBody}
		sentAt := time.Now()
		var sendErr error
		var configID uint64
		if ctx.Mailer == nil {
			sendErr = mailer.ErrUnconfigured
		} else {
			configID, sendErr = app.SendTrackedMail(r.Context(), ctx.Mailer, msg)
		}
		logMailSendResult(ctx, r, configID, sentAt, to, subject, textBody, sendErr, def.Code, lang)
		writeMailSendResult(w, r, sendErr)
	}
}
