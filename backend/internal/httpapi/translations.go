package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/app"
	pkgi18n "dragz-admin/backend/internal/pkg/i18n"
	"dragz-admin/backend/internal/pkg/translate"
	"dragz-admin/backend/internal/store"
)

// The translation management page: the preset-data texts of every language the
// product ships, edited side by side.
//
// Scope is preset data only — menu names, permission button labels, roles,
// departments, positions, jobs and storage configs, i.e. the rows migrations
// and plugin seeds write. Interface copy (buttons, form labels, hints) is *not*
// here: it ships with the binary as message packs (locale/*.json plus the
// admin's locales), so changing it is a code change and every install gets it.
//
// One row is one entity, listed with the Chinese text its owning table holds and
// the primary target language from sys_translation (pkg/i18n.TargetLanguage).
// Both columns are editable in the same save, so the page no longer follows the
// interface language: an English operator sees the Chinese source too, and can
// fix it without switching the UI. Chinese writes the owning column, the target
// writes a sys_translation row, and clearing the target deletes that row so the
// entity falls back to Chinese.

type saveTranslationRequest struct {
	Code string `json:"code"`
	Lang string `json:"lang"`
	// Source is the Chinese text of the same entity. When the field is present
	// (even empty) the request is a two-column save from the translation page:
	// the source is written to the owning table and Value to the primary target
	// language in one call. Absent means the older single-language save, where
	// the request language decides which column is written.
	Source *string `json:"source"`
	Value  string  `json:"value"`
	// Values is the multi-language shape used by the management page: one
	// editable text per registered target language, keyed by language code.
	// When present it takes precedence over the single Value/ Lang pair, so a
	// drawer save writes every language in one request. An empty text clears
	// that language's record, matching the single-column behaviour.
	Values map[string]string `json:"values"`
}

// isSourceLang reports the language preset data is authored in. Those records
// are not rows of sys_translation: they are the owning table's text column.
func isSourceLang(lang string) bool {
	return lang == pkgi18n.SourceLanguage
}

// translationLang decides which language a translation request is about: the
// lang the client names when it names one, otherwise the language the request
// itself is written in. That is the same rule the entity pages use — the text
// you submit belongs to the language you are looking at — so the admin page
// needs no language picker of its own: it follows the interface language.
func translationLang(r *http.Request, raw string) (string, string) {
	lang := strings.TrimSpace(raw)
	if lang == "" {
		lang = pkgi18n.Lang(r)
	}
	code, ok := pkgi18n.Resolve(lang)
	if !ok {
		return "", "errors.translation_lang_unsupported"
	}
	return code, ""
}

// translationPageLang is the language the translation management page edits:
// the primary target, never the interface language. The page shows the Chinese
// source next to this language, so an operator working in Chinese who adds an
// English text must not have "zh" decide which column is written — that would
// overwrite the source instead of creating a translation.
func translationPageLang(raw string) (string, string) {
	lang := strings.TrimSpace(raw)
	if lang == "" {
		lang = pkgi18n.TargetLanguage()
	}
	if lang == "" {
		return "", "errors.translation_lang_unsupported"
	}
	code, ok := pkgi18n.Resolve(lang)
	if !ok {
		return "", "errors.translation_lang_unsupported"
	}
	return code, ""
}

// saveSourceText writes one Chinese record: the entity is addressed by its key,
// and an unknown or already deleted entity is reported the way a missing
// translation record is.
func saveSourceText(w http.ResponseWriter, r *http.Request, ctx *app.Context, req saveTranslationRequest, value string) {
	if req.Code == "" {
		fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
		return
	}
	if err := ctx.Auth.SetSourceText(r.Context(), req.Code, value); err != nil {
		switch {
		case errors.Is(err, store.ErrUnknownCode), errors.Is(err, store.ErrSourceEntityNotFound):
			fail(w, r, http.StatusNotFound, 40400, "errors.translation_not_found")
		default:
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
		}
		return
	}
	ok(w, r, nil)
}

// normalizeTranslationValues validates the multi-language save payload before
// anything is written: a typo in a language code must not leave the Chinese
// source rewritten with no translations attached. Codes are resolved through
// the same registry as every other translation endpoint, and the source
// language is rejected because it lives in the owning table, not sys_translation.
func normalizeTranslationValues(raw map[string]string) (map[string]string, string) {
	out := make(map[string]string, len(raw))
	for lang, text := range raw {
		code, ok := pkgi18n.Resolve(strings.TrimSpace(lang))
		if !ok || !pkgi18n.IsTarget(code) {
			return nil, "errors.translation_lang_unsupported"
		}
		out[code] = strings.TrimSpace(text)
	}
	return out, ""
}

// saveEntityTexts writes both halves of one entity in a single request: the
// Chinese text into the owning table and the target language(s) into
// sys_translation. The page edits them side by side, so a save must not land
// half-way — the source goes first and a failed translation write is reported
// instead of leaving the two columns out of sync. Clearing a target text
// deletes its record, which is how an entity falls back to Chinese.
func saveEntityTexts(w http.ResponseWriter, r *http.Request, ctx *app.Context, req saveTranslationRequest) {
	if req.Code == "" {
		fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
		return
	}
	source := strings.TrimSpace(*req.Source)
	if source == "" {
		fail(w, r, http.StatusBadRequest, 40000, "errors.translation_source_required")
		return
	}
	if req.Values != nil {
		// All language codes are checked together, before the source write,
		// so a bad key in one column cannot rewrite Chinese and then abort.
		values, messageKey := normalizeTranslationValues(req.Values)
		if messageKey != "" {
			fail(w, r, http.StatusBadRequest, 40000, messageKey)
			return
		}
		if err := ctx.Auth.SetSourceText(r.Context(), req.Code, source); err != nil {
			switch {
			case errors.Is(err, store.ErrUnknownCode), errors.Is(err, store.ErrSourceEntityNotFound):
				fail(w, r, http.StatusNotFound, 40400, "errors.translation_not_found")
			default:
				fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			}
			return
		}
		for lang, value := range values {
			if value == "" {
				if _, err := ctx.Auth.DeleteTranslationForEntity(r.Context(), req.Code, lang); err != nil {
					fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
					return
				}
				continue
			}
			if err := ctx.Auth.CreateTranslation(r.Context(), req.Code, lang, value); err != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
				return
			}
		}
		ok(w, r, nil)
		return
	}
	// Legacy single-column save: the page names the target language it is
	// editing; un-named requests keep the historical primary-target behaviour.
	lang, langErr := translationPageLang(req.Lang)
	if langErr != "" {
		fail(w, r, http.StatusBadRequest, 40000, langErr)
		return
	}
	if err := ctx.Auth.SetSourceText(r.Context(), req.Code, source); err != nil {
		switch {
		case errors.Is(err, store.ErrUnknownCode), errors.Is(err, store.ErrSourceEntityNotFound):
			fail(w, r, http.StatusNotFound, 40400, "errors.translation_not_found")
		default:
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
		}
		return
	}
	value := strings.TrimSpace(req.Value)
	if value == "" {
		// An empty target text clears the record; removing nothing is fine here,
		// because the entity simply has no translation in this language.
		if _, err := ctx.Auth.DeleteTranslationForEntity(r.Context(), req.Code, lang); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		ok(w, r, nil)
		return
	}
	if err := ctx.Auth.CreateTranslation(r.Context(), req.Code, lang, value); err != nil {
		fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
		return
	}
	ok(w, r, nil)
}

// translateRequest asks for one machine translation of a preset text.
type translateRequest struct {
	// Target overrides the language to translate into; empty means the primary
	// target language the page edits ("en").
	Target string `json:"target"`
	// Source overrides the language the text is written in; empty means the
	// language preset data is authored in ("zh"). The page has a translate
	// button on both columns, so either side can be the one being typed.
	Source string `json:"source"`
	// Text is the text to translate, in Source.
	Text string `json:"text"`
}

// translateTextHandler fills one language column from another so an operator
// only writes each text once.
//
// It is a separate endpoint rather than a server-side step of create/update on
// purpose: showing the result in an editable column keeps the correction step,
// and doing it inside the save would make every write wait on a third-party
// service.
//
// Both directions go through here: the page's Chinese column translates into the
// target language and the target column translates back into Chinese, so a
// translator can start from whichever side they already have.
//
// Failures are reported as 502: the request was valid, a dependency was not. The
// page shows that as "type the translation yourself", never as an empty column.
func translateTextHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req translateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		target, langErr := translationPageLang(req.Target)
		if langErr != "" {
			fail(w, r, http.StatusBadRequest, 40000, langErr)
			return
		}
		source := strings.TrimSpace(req.Source)
		if source == "" {
			source = pkgi18n.SourceLanguage
		}
		resolved, supported := pkgi18n.Resolve(source)
		if !supported {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_lang_unsupported")
			return
		}
		source = resolved
		// Translating a language into itself would only echo the text back as if
		// it were a result, so the caller has to mean it to send the pair.
		if source == target {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		if ctx.Translate == nil {
			fail(w, r, http.StatusBadGateway, 50200, "errors.translation_service_unavailable")
			return
		}
		result, err := ctx.Translate.Translate(r.Context(), req.Text, source, target)
		switch {
		case errors.Is(err, translate.ErrEmptyText):
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_source_required")
		case errors.Is(err, translate.ErrTooLong):
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_text_too_long")
		case err != nil:
			logx.Errorw("machine translation failed",
				logx.Field("source", source),
				logx.Field("target", target),
				logx.Field("error", err.Error()),
			)
			fail(w, r, http.StatusBadGateway, 50200, "errors.translation_service_unavailable")
		default:
			ok(w, r, map[string]any{
				"text":     result.Text,
				"provider": result.Provider,
				"cached":   result.Cached,
			})
		}
	}
}

// normalizeTranslationStatus maps the list's status filter to one of the three
// values the SQL understands. An empty filter means "all".
func normalizeTranslationStatus(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "all":
		return "all", true
	case "translated", "untranslated":
		return strings.ToLower(strings.TrimSpace(raw)), true
	default:
		return "", false
	}
}

// translationListItem is the management page's list row: the preset code, the
// Chinese source from the owning table, and the registered English value. The
// old display id, per-language maps and stale flags are intentionally absent.
type translationListItem struct {
	Code string `json:"code"`
	ZhCN string `json:"zhCN"`
	En   string `json:"en"`
}

func listTranslationsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		namespace, okNamespace := store.NormalizeTranslationNamespace(query.Get("namespace"))
		if !okNamespace {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_namespace_unsupported")
			return
		}
		status, okStatus := normalizeTranslationStatus(query.Get("status"))
		if !okStatus {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_status_unsupported")
			return
		}
		// One row per preset entity, with the Chinese source and every registered
		// target language side by side. Status is evaluated against the primary
		// target — the language the list's English column shows today.
		langs := pkgi18n.TargetLanguages()
		rows, total, err := ctx.Auth.ListEntityTranslationsForLanguages(
			r.Context(), langs, status, query.Get("keyword"), namespace, page, pageSize)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_list_failed")
			return
		}
		items := make([]translationListItem, 0, len(rows))
		for _, row := range rows {
			items = append(items, translationListItem{
				Code: row.Code,
				ZhCN: row.Source,
				En:   row.Value,
			})
		}
		ok(w, r, map[string]any{
			"items": items, "total": total, "page": page, "pageSize": pageSize,
		})
	}
}

// listUntranslatedEntitiesHandler feeds the "add translation" form: it offers
// the preset entities that have no record yet in the primary target language.
// It deliberately ignores the interface language — the form always adds a
// translation, never a Chinese source (every entity already has one).
func listUntranslatedEntitiesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		lang, langErr := translationPageLang(query.Get("lang"))
		if langErr != "" {
			fail(w, r, http.StatusBadRequest, 40000, langErr)
			return
		}
		items, err := ctx.Auth.UntranslatedEntities(r.Context(), lang, query.Get("keyword"))
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_list_failed")
			return
		}
		ok(w, r, items)
	}
}

// automaticTranslation renders a Chinese source into the primary target
// language. It returns the translated text and an empty message key on success,
// or an empty text and the locale key the caller should fail with.
//
// A blank source returns "no error, no text": the caller's own validation
// reports that case, and this helper must not invent a message for it.
func automaticTranslation(r *http.Request, ctx *app.Context, source string) (string, string) {
	text := strings.TrimSpace(source)
	if text == "" {
		return "", ""
	}
	if ctx.Translate == nil {
		return "", "errors.translation_service_unavailable"
	}
	result, err := ctx.Translate.Translate(r.Context(), text, pkgi18n.SourceLanguage, pkgi18n.TargetLanguage())
	switch {
	case errors.Is(err, translate.ErrTooLong):
		return "", "errors.translation_text_too_long"
	case err != nil:
		logx.Errorw("automatic translation failed on save", logx.Field("error", err.Error()))
		return "", "errors.translation_service_unavailable"
	}
	return result.Text, ""
}

func createTranslationHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveTranslationRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Code == "" {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		if req.Source != nil {
			// A create can arrive with the target column still empty: the operator
			// typed the source and saved before the automatic translation came
			// back. Fill it here — storing a blank translation would mean "no
			// translation" and silently discard the record being asked for.
			// Editing an existing row keeps the blank-is-delete semantics, so the
			// fallback is create-only.
			if strings.TrimSpace(req.Value) == "" {
				translated, messageKey := automaticTranslation(r, ctx, *req.Source)
				if messageKey != "" {
					status, code := http.StatusBadGateway, 50200
					if messageKey == "errors.translation_text_too_long" {
						status, code = http.StatusBadRequest, 40000
					}
					fail(w, r, status, code, messageKey)
					return
				}
				req.Value = translated
			}
			saveEntityTexts(w, r, ctx, req)
			return
		}
		// The form adds a translation to an existing entity, so an unnamed
		// language is the primary target rather than the interface language.
		lang, langErr := translationPageLang(req.Lang)
		if langErr != "" {
			fail(w, r, http.StatusBadRequest, 40000, langErr)
			return
		}
		value := strings.TrimSpace(req.Value)
		if value == "" {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_value_required")
			return
		}
		if isSourceLang(lang) {
			saveSourceText(w, r, ctx, req, value)
			return
		}
		if err := ctx.Auth.CreateTranslation(r.Context(), req.Code, lang, value); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		ok(w, r, nil)
	}
}

func updateTranslationHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveTranslationRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		if req.Source != nil {
			// Two-column save from the management page: rows are addressed by
			// code (PUT .../translations/menu.dashboard), so the path is not a
			// numeric id. code in the body is what write-back uses.
			saveEntityTexts(w, r, ctx, req)
			return
		}
		rawID, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		id := int64(rawID)
		lang, langErr := translationLang(r, req.Lang)
		if langErr != "" {
			fail(w, r, http.StatusBadRequest, 40000, langErr)
			return
		}
		value := strings.TrimSpace(req.Value)
		if isSourceLang(lang) {
			// The id of a Chinese row is a display key: the entity itself is
			// addressed by code, and its text may never be blanked.
			if value == "" {
				fail(w, r, http.StatusBadRequest, 40000, "errors.translation_source_required")
				return
			}
			saveSourceText(w, r, ctx, req, value)
			return
		}
		err := ctx.Auth.UpdateTranslation(r.Context(), id, lang, value)
		switch {
		case errors.Is(err, store.ErrTranslationNotFound):
			fail(w, r, http.StatusNotFound, 40400, "errors.translation_not_found")
		case errors.Is(err, store.ErrTranslationConflict):
			// Unreachable with English as the only target (a record cannot
			// move onto its own language) but kept so a second registered
			// language gets a clear 409 instead of a 500.
			fail(w, r, http.StatusConflict, 40900, "errors.translation_lang_conflict")
		case err != nil:
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
		default:
			ok(w, r, nil)
		}
	}
}

func deleteTranslationHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// The page lists one row per preset entity and its id is a display key
		// (ListSourceEntities), so a delete names the entity instead of the
		// record: nothing in the grid carries a sys_translation id, which is why
		// there is no id-addressed branch here. It removes translations only:
		// the entity falls back to its Chinese source, and the source itself is
		// the entity, so this page never deletes preset data.
		query := r.URL.Query()
		key := strings.TrimSpace(query.Get("code"))
		if key == "" {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		// `all=true` is the management page's delete: one row is one entity,
		// and clearing it must not leave translations in other languages
		// behind. Deleting nothing is a success there — the delete icon is
		// available on every row, including ones with no translation yet —
		// while the language-specific legacy call still reports a stale row
		// as 404.
		if raw := query.Get("all"); raw != "" {
			all, err := strconv.ParseBool(raw)
			if err != nil {
				fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
				return
			}
			if all {
				if _, err := ctx.Auth.DeleteAndHideTranslationsForEntity(r.Context(), key); err != nil {
					fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
					return
				}
				ok(w, r, nil)
				return
			}
		}
		lang, langErr := translationPageLang(query.Get("lang"))
		if langErr != "" {
			fail(w, r, http.StatusBadRequest, 40000, langErr)
			return
		}
		removed, err := ctx.Auth.DeleteTranslationForEntity(r.Context(), key, lang)
		switch {
		case err != nil:
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
		case !removed:
			// A stale row (another operator cleared it, or a code change
			// rekeyed the entity) must not report success: the caller would
			// keep showing a translation that no longer exists.
			fail(w, r, http.StatusNotFound, 40400, "errors.translation_not_found")
		default:
			ok(w, r, nil)
		}
	}
}

// deleteTranslationByCodeHandler is the management page's code-addressed delete:
// one row is one preset entity, so removing it drops every translation filed
// under that code in every language — English and Chinese locales alike — and
// hides the code from later lists. The preset entity itself is kept — it owns
// the Chinese name shown on menus and dictionaries. There is no synthetic id
// to look up, and deleting a code with no translations is a successful no-op.
func deleteTranslationByCodeHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Prefer the query value. Entity keys contain dots, and the path segment
		// can be cut at the last one, which would hide a different code and
		// leave the Chinese source row on the list.
		code := strings.TrimSpace(r.URL.Query().Get("code"))
		if code == "" {
			code = strings.TrimSpace(pathvar.Vars(r)["code"])
		}
		if decoded, err := url.PathUnescape(code); err == nil {
			code = strings.TrimSpace(decoded)
		}
		if code == "" {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		if _, err := ctx.Auth.DeleteAndHideTranslationsForEntity(r.Context(), code); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		ok(w, r, nil)
	}
}

// translationLanguagesHandler feeds the page's language picker and its
// completion bar: every registered target language with the preset-entity
// total, how many entities it has a visible translation for, and how many of
// those are stale. Languages with no rows report zeros rather than vanishing,
// so the picker always offers the full set.
func translationLanguagesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		stats, err := ctx.Auth.PresetTranslationStats(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_list_failed")
			return
		}
		byLang := make(map[string]store.TranslationStat, len(stats))
		for _, stat := range stats {
			byLang[stat.Lang] = stat
		}
		var total int64
		if len(stats) > 0 {
			total = stats[0].Total
		}
		targets := make([]store.TranslationStat, 0, len(pkgi18n.TargetLanguages()))
		for _, code := range pkgi18n.TargetLanguages() {
			stat := byLang[code]
			stat.Lang = code
			stat.Total = total
			targets = append(targets, stat)
		}
		ok(w, r, map[string]any{
			"source":  pkgi18n.SourceLanguage,
			"targets": targets,
		})
	}
}

// exportTranslationsHandler writes a single sheet under the default name
// ("Sheet1"), mirroring the translation page's list columns: 标识, 中文, then
// one column per registered target language (英文 for en). Every catalog
// entity is listed, blanks included, so an export can be edited in a
// spreadsheet and fed straight back through the import endpoint.
func exportTranslationsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		namespace, okNamespace := store.NormalizeTranslationNamespace(query.Get("namespace"))
		if !okNamespace {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_namespace_unsupported")
			return
		}
		langs := pkgi18n.TargetLanguages()
		// The whole catalog, not one page: exports are for review and editors.
		items, _, err := ctx.Auth.ListSourceTranslations(r.Context(), "", namespace, 1, 10000)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_list_failed")
			return
		}
		keys := make([]string, 0, len(items))
		for _, item := range items {
			keys = append(keys, item.Code)
		}
		// 表头与列表字段一致：标识、中文、每个目标语言一列（按请求语言本地化）
		header := []any{
			localized(r, "export.translation_key"),
			localized(r, "export.translation_source"),
		}
		for _, lang := range langs {
			header = append(header, localized(r, "export.translation_target."+lang))
		}
		// Fetch every language's values up front so rows are written in one pass.
		valuesByLang := make(map[string]map[string]string, len(langs))
		for _, lang := range langs {
			values, err := ctx.Auth.TranslationsByKey(r.Context(), lang, keys)
			if err != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_list_failed")
				return
			}
			valuesByLang[lang] = values
		}
		book := excelize.NewFile()
		defer func() { _ = book.Close() }()
		const sheet = "Sheet1"
		if err := book.SetSheetRow(sheet, "A1", &header); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_export_failed")
			return
		}
		for row, item := range items {
			record := []any{item.Code, item.Source}
			for _, lang := range langs {
				record = append(record, valuesByLang[lang][item.Code])
			}
			cell := fmt.Sprintf("A%d", row+2)
			if err := book.SetSheetRow(sheet, cell, &record); err != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_export_failed")
				return
			}
		}
		var buf bytes.Buffer
		if err := book.Write(&buf); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_export_failed")
			return
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="translations.xlsx"`)
		_, _ = w.Write(buf.Bytes())
	}
}

// importTranslationsHandler reads the workbook back in, looping over every
// sheet. The current export writes one default-named sheet ("Sheet1") in the
// list layout — (code, source, value per target language in registration
// order) — while legacy workbooks carry one sheet per language named after it
// with (code, source, value). The source column is reference only —
// Chinese still lives in the owning table — while a value writes or clears a
// translation. Rows are validated one by one; a bad entity or language is
// skipped, never fatal, so one bad line cannot reject a hundred good ones.
func importTranslationsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		defer func() { _ = file.Close() }()
		book, err := excelize.OpenReader(file)
		if err != nil {
			fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
			return
		}
		defer func() { _ = book.Close() }()
		imported, skipped := 0, 0
		applyValue := func(code, lang, value string) {
			if !pkgi18n.IsTarget(lang) {
				return
			}
			if value == "" {
				if _, err := ctx.Auth.DeleteTranslationForEntity(r.Context(), code, lang); err != nil {
					skipped++
				}
				return
			}
			if err := ctx.Auth.CreateTranslation(r.Context(), code, lang, value); err != nil {
				skipped++
				return
			}
			imported++
		}
		langs := pkgi18n.TargetLanguages()
		for _, sheet := range book.GetSheetList() {
			name := strings.TrimSpace(sheet)
			wide := name == "Sheet1"
			if !wide && !pkgi18n.IsTarget(name) {
				continue // neither the default sheet nor a language sheet
			}
			rows, err := book.GetRows(sheet)
			if err != nil {
				fail(w, r, http.StatusBadRequest, 40000, "errors.translation_invalid_request")
				return
			}
			for index, row := range rows {
				if index == 0 {
					continue // header
				}
				code := ""
				if len(row) > 0 {
					code = strings.TrimSpace(row[0])
				}
				if code == "" || !ctx.Auth.PresetEntityExists(r.Context(), code) {
					skipped++
					continue
				}
				if wide {
					// 列表布局：第 3 列起按注册顺序对应各目标语言
					for i, lang := range langs {
						value := ""
						if column := 2 + i; column < len(row) {
							value = strings.TrimSpace(row[column])
						}
						applyValue(code, lang, value)
					}
					continue
				}
				value := ""
				if len(row) > 2 {
					value = strings.TrimSpace(row[2])
				}
				applyValue(code, name, value)
			}
		}
		ok(w, r, map[string]any{"imported": imported, "skipped": skipped})
	}
}

// purgeOrphansHandler deletes translation rows whose entity left the preset
// catalog. Every list joins v_preset_entity, so such rows are invisible and
// harmless until their key is reused — but they accumulate after deletions and
// bypassed rekeys, and this is the maintenance button mainstream tools offer.
func purgeOrphansHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		removed, err := ctx.Auth.PurgeOrphanTranslations(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.translation_save_failed")
			return
		}
		ok(w, r, map[string]any{"removed": removed})
	}
}
