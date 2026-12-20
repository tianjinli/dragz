package httpapi

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/smstemplate"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	pkgi18n "dragz-admin/backend/internal/pkg/i18n"
	"dragz-admin/backend/internal/sms"
	"dragz-admin/backend/internal/store"
)

// smsTemplateItem is one row of the 短信模板 list: the code-defined template
// merged with its database state.
type smsTemplateItem struct {
	Code               string                  `json:"code"`
	Name               string                  `json:"name"`
	Category           string                  `json:"category"`
	DisableLocked      bool                    `json:"disableLocked"`
	Enabled            bool                    `json:"enabled"`
	ProviderTemplateID string                  `json:"providerTemplateId"`
	Langs              []string                `json:"langs"`
	Overridden         bool                    `json:"overridden"`
	UpdatedAt          *time.Time              `json:"updatedAt"`
	Variables          []smstemplate.Variable  `json:"variables"`
}

type smsTemplateContentResponse struct {
	Code           string                 `json:"code"`
	Lang           string                 `json:"lang"`
	Content        string                 `json:"content"`
	Overridden     bool                   `json:"overridden"`
	DefaultContent string                 `json:"defaultContent"`
	Variables      []smstemplate.Variable `json:"variables"`
}

type saveSmsTemplateContentRequest struct {
	Lang               string  `json:"lang"`
	Content            string  `json:"content"`
	ProviderTemplateID *string `json:"providerTemplateId"`
}

type smsTemplateLangRequest struct {
	Lang string `json:"lang"`
}

type smsTemplateTestRequest struct {
	Phone string `json:"phone"`
	Lang  string `json:"lang"`
}

type smsTemplatePreviewResponse struct {
	Code    string `json:"code"`
	Lang    string `json:"lang"`
	Content string `json:"content"`
}

// loadSmsTemplate reads the enabled flag and the language override for one
// template. Any store failure degrades to "enabled, code default" so security
// verification codes never stop because of template data problems.
func loadSmsTemplate(ctx context.Context, auth *store.AuthRepository, code, lang string) (smstemplate.Definition, *smstemplate.Content, bool) {
	def, ok := smstemplate.Get(code)
	if !ok {
		return smstemplate.Definition{}, nil, false
	}
	enabled := true
	var override *smstemplate.Content
	if auth != nil {
		if row, err := auth.SmsTemplateByCode(ctx, code); err == nil {
			enabled = row.Enabled
		}
		if contents, err := auth.SmsTemplateContentsByCode(ctx, code); err == nil {
			if c, found := contents[smstemplate.NormalizeLang(lang)]; found {
				override = &smstemplate.Content{Content: c.Content}
			}
		}
	}
	return def, override, enabled
}

func listSmsTemplatesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := ctx.Auth.ListSmsTemplates(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.sms_template_list_failed")
			return
		}
		byCode := make(map[string]store.SmsTemplate, len(rows))
		for _, row := range rows {
			byCode[row.Code] = row
		}
		// One query for every override row; grouped per template below.
		contentRows, err := ctx.Auth.SmsTemplateContentRows(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.sms_template_list_failed")
			return
		}
		contentsByCode := make(map[string][]store.SmsTemplateContentRow, len(rows))
		for _, row := range contentRows {
			contentsByCode[row.Code] = append(contentsByCode[row.Code], row)
		}
		lang := pkgi18n.Lang(r)
		defs := smstemplate.All()
		items := make([]smsTemplateItem, 0, len(defs))
		for _, def := range defs {
			row, exists := byCode[def.Code]
			enabled := true
			providerTemplateID := ""
			var updatedAt *time.Time
			if exists {
				enabled = row.Enabled
				providerTemplateID = row.ProviderTemplateID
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
			items = append(items, smsTemplateItem{
				Code:               def.Code,
				Name:               def.Name(lang),
				Category:           def.Category,
				DisableLocked:      def.DisableLocked,
				Enabled:            enabled,
				ProviderTemplateID: providerTemplateID,
				Langs:              langs,
				Overridden:         len(langs) > 0,
				UpdatedAt:          updatedAt,
				Variables:          def.Variables,
			})
		}
		ok(w, r, items)
	}
}

func getSmsTemplateContentHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := smstemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.sms_template_not_found")
			return
		}
		lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
		if lang == "" {
			lang = smstemplate.NormalizeLang(pkgi18n.Lang(r))
		}
		if lang != "zh" && lang != "en" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_template_lang_invalid")
			return
		}
		contents, err := ctx.Auth.SmsTemplateContentsByCode(r.Context(), code)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.sms_template_load_failed")
			return
		}
		var override *smstemplate.Content
		overridden := false
		if c, found := contents[lang]; found {
			override = &smstemplate.Content{Content: c.Content}
			overridden = true
		}
		effective := smstemplate.Merge(def, lang, override)
		// Defaults resolve through the same merge as the effective content, so
		// a language without its own code default falls back to zh here too.
		defaults := smstemplate.Merge(def, lang, nil)
		ok(w, r, smsTemplateContentResponse{
			Code:           def.Code,
			Lang:           lang,
			Content:        effective.Content,
			Overridden:     overridden,
			DefaultContent: defaults.Content,
			Variables:      def.Variables,
		})
	}
}

func saveSmsTemplateContentHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := smstemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.sms_template_not_found")
			return
		}
		var req saveSmsTemplateContentRequest
		if !decode(w, r, &req) {
			return
		}
		lang := strings.ToLower(strings.TrimSpace(req.Lang))
		if err := smstemplate.ValidateOverride(lang, req.Content); err != nil {
			switch {
			case errors.Is(err, smstemplate.ErrUnsupportedLang):
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_template_lang_invalid")
			case errors.Is(err, smstemplate.ErrContentTooLong):
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_template_content_too_long")
			default:
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_template_content_invalid")
			}
			return
		}
		operatorID, _ := currentUserID(r.Context())
		// Only persist content that actually differs from the code default, so a
		// save never snapshots the defaults into the override row. A draft that
		// matches the default removes the row entirely.
		normalized := smstemplate.NormalizeOverride(def, lang, smstemplate.Content{Content: req.Content})
		var providerTemplateID *string
		if req.ProviderTemplateID != nil {
			trimmed := strings.TrimSpace(*req.ProviderTemplateID)
			providerTemplateID = &trimmed
		}
		var err error
		if normalized.Content == "" && providerTemplateID == nil {
			err = ctx.Auth.DeleteSmsTemplateContent(r.Context(), code, lang, operatorID)
		} else {
			err = ctx.Auth.SaveSmsTemplateContent(
				r.Context(), code, lang, normalized.Content, providerTemplateID, operatorID,
			)
		}
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.sms_template_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.sms_template_save_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func setSmsTemplateEnabledHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := smstemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.sms_template_not_found")
			return
		}
		var req struct {
			Enabled bool `json:"enabled"`
		}
		if !decode(w, r, &req) {
			return
		}
		if !req.Enabled && def.DisableLocked {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_template_disable_locked")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.SetSmsTemplateEnabled(r.Context(), code, req.Enabled, operatorID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.sms_template_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.sms_template_save_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func resetSmsTemplateHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		if _, exists := smstemplate.Get(code); !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.sms_template_not_found")
			return
		}
		var req smsTemplateLangRequest
		if r.Body != nil && r.ContentLength != 0 {
			if !decode(w, r, &req) {
				return
			}
		}
		// An empty lang resets every language; a given lang resets only it.
		lang := strings.ToLower(strings.TrimSpace(req.Lang))
		if lang != "" && lang != "zh" && lang != "en" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_template_lang_invalid")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.ResetSmsTemplate(r.Context(), code, lang, operatorID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.sms_template_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.sms_template_save_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func previewSmsTemplateHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := smstemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.sms_template_not_found")
			return
		}
		var req smsTemplateLangRequest
		if r.Body != nil && r.ContentLength != 0 {
			if !decode(w, r, &req) {
				return
			}
		}
		lang := strings.ToLower(strings.TrimSpace(req.Lang))
		if lang == "" {
			lang = smstemplate.NormalizeLang(pkgi18n.Lang(r))
		}
		if lang != "zh" && lang != "en" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_template_lang_invalid")
			return
		}
		_, override, _ := loadSmsTemplate(r.Context(), ctx.Auth, code, lang)
		vars := smstemplate.MockVars(def, lang)
		vars["site_name"] = mailSiteName(r.Context(), ctx.Auth, lang)
		content, err := smstemplate.Render(lang, def, override, vars)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.sms_template_render_failed")
			return
		}
		ok(w, r, smsTemplatePreviewResponse{Code: def.Code, Lang: lang, Content: content})
	}
}

func testSmsTemplateHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code := pathvarValue(r, "code")
		def, exists := smstemplate.Get(code)
		if !exists {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.sms_template_not_found")
			return
		}
		var req smsTemplateTestRequest
		if !decode(w, r, &req) {
			return
		}
		phone := strings.TrimSpace(req.Phone)
		if phone == "" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_phone_required")
			return
		}
		if !sms.ValidatePhone(phone) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_phone_invalid")
			return
		}
		lang := strings.ToLower(strings.TrimSpace(req.Lang))
		if lang == "" {
			lang = smstemplate.NormalizeLang(pkgi18n.Lang(r))
		}
		if lang != "zh" && lang != "en" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_template_lang_invalid")
			return
		}
		// Test sending is an SMS-only action: refuse up front when no usable
		// default gateway exists instead of rendering and failing at send time.
		if ctx.Sms == nil || !ctx.Sms.Configured(r.Context()) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_not_configured")
			return
		}
		vars := smstemplate.MockVars(def, lang)
		vars["site_name"] = mailSiteName(r.Context(), ctx.Auth, lang)
		if err := ctx.Sms.SendTemplate(r.Context(), code, phone, lang, vars); err != nil {
			if errors.Is(err, sms.ErrUnconfigured) {
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.sms_not_configured")
				return
			}
			fail(w, r, http.StatusBadGateway, 50201, "errors.sms_template_test_failed", map[string]any{
				"Detail": err.Error(),
			})
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}
