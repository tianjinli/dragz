package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// translationCacheTTL bounds how long a cached language translation set may
// serve reads. Admin-scale write frequency plus full invalidation on every
// write make this a safety net for multi-replica deployments, not the main
// freshness mechanism.
const translationCacheTTL = 5 * time.Minute

// translationCache is the single-process cache behind TranslationsByKey, the
// lookup localizePreset runs for nearly every list response. Translations are
// global, so entries are keyed by language only and hold the whole
// code→value map for that language. Every write clears the whole map.
type translationCache struct {
	mu    sync.RWMutex
	items map[string]translationCacheEntry
}

type translationCacheEntry struct {
	values  map[string]string
	expires time.Time
}

func (c *translationCache) get(lang string) (map[string]string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.items[lang]
	if !ok || time.Now().After(entry.expires) {
		return nil, false
	}
	return entry.values, true
}

func (c *translationCache) put(lang string, values map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = make(map[string]translationCacheEntry)
	}
	c.items[lang] = translationCacheEntry{
		values: values, expires: time.Now().Add(translationCacheTTL),
	}
}

func (c *translationCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = nil
}

// translationPattern turns a user keyword into an ILIKE pattern; an empty
// keyword becomes "" which the queries treat as "no filter".
func translationPattern(keyword string) string {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return ""
	}
	return "%" + keyword + "%"
}

// The code namespaces the translation management page may offer. Other
// namespaces (role/dept/post/job/storage/dicttype) may still exist in
// sys_translation for runtime lookups, but are not listed or created here:
//   menu.<menu code>          page/directory rows of sys_menu
//   perm.<permission code>    button rows of sys_menu (written by the sync)
//   dict.<dict code>          built-in (is_system) sys_dict_type name
//   dict.<dict code>.<value>  built-in (is_system) sys_dict_item labels

// knownTranslationNamespaces is the fixed set the translation page may filter
// by. An empty filter means "all of these"; anything outside this set is
// refused so a typo cannot silently return an empty page.
var knownTranslationNamespaces = map[string]struct{}{
	"menu": {}, "perm": {}, "dict": {}, "operation": {},
}

// NormalizeTranslationNamespace trims a list filter. Empty is valid (no
// filter); a non-empty value must be one of the known namespaces.
func NormalizeTranslationNamespace(raw string) (string, bool) {
	namespace := strings.TrimSpace(raw)
	if namespace == "" {
		return "", true
	}
	_, ok := knownTranslationNamespaces[namespace]
	return namespace, ok
}

// ErrUnknownCode is returned for a code in a namespace that has no
// source column to write to.
var ErrUnknownCode = errors.New("unknown translation entity")

// ErrSourceEntityNotFound is returned when the row a code addresses no
// longer exists — it was deleted, or its code changed under us.
var ErrSourceEntityNotFound = errors.New("translation source entity not found")

// splitTranslationKey breaks "role.admin.remark" into the namespace, the code
// the owning table is addressed by, and whether the target is the remark
// column instead of the name. Namespaces all end in a dot, so the first one
// that matches is the only one that can. The .remark suffix is stripped only
// for the namespaces that actually have a remark column — a dict item whose
// business value happens to end in ".remark" must keep its key intact.
func splitTranslationKey(translationCode string) (namespace, code string, remark bool, ok bool) {
	index := strings.Index(translationCode, ".")
	if index <= 0 || index == len(translationCode)-1 {
		return "", "", false, false
	}
	namespace, code = translationCode[:index], translationCode[index+1:]
	if (namespace == "role" || namespace == "post") && strings.HasSuffix(code, ".remark") {
		code = strings.TrimSuffix(code, ".remark")
		remark = true
	}
	if code == "" {
		return "", "", false, false
	}
	return namespace, code, remark, true
}

// writeSourceText updates the source-language column one code addresses
// and reports how many rows it touched. Adding a translatable namespace means
// a UNION in v_preset_entity plus one case here.
func (r *AuthRepository) writeSourceText(ctx context.Context, namespace, code, value string, remark bool) (int64, error) {
	switch namespace {
	case "menu", "perm":
		return r.queries.SetMenuSourceText(ctx, sqlcstore.SetMenuSourceTextParams{Value: value, Code: code, Actor: actorID(ctx)})
	case "role":
		if remark {
			return r.queries.SetRoleSourceRemark(ctx, sqlcstore.SetRoleSourceRemarkParams{Value: value, Code: code, Actor: actorID(ctx)})
		}
		return r.queries.SetRoleSourceText(ctx, sqlcstore.SetRoleSourceTextParams{Value: value, Code: code, Actor: actorID(ctx)})
	case "dept":
		return r.queries.SetDepartmentSourceText(ctx, sqlcstore.SetDepartmentSourceTextParams{Value: value, Code: code, Actor: actorID(ctx)})
	case "post":
		if remark {
			return r.queries.SetPositionSourceRemark(ctx, sqlcstore.SetPositionSourceRemarkParams{Value: value, Code: code, Actor: actorID(ctx)})
		}
		return r.queries.SetPositionSourceText(ctx, sqlcstore.SetPositionSourceTextParams{Value: value, Code: code, Actor: actorID(ctx)})
	case "job":
		// Jobs are keyed by row id now: job.<id>. A legacy job.<code> key
		// that survived the migration has no row to write and is ignored.
		jobID, err := strconv.ParseUint(code, 10, 64)
		if err != nil || jobID == 0 {
			return 0, ErrUnknownCode
		}
		return r.queries.SetJobSourceText(ctx, sqlcstore.SetJobSourceTextParams{Value: value, ID: jobID, Actor: actorID(ctx)})
	case "storage":
		return r.queries.SetStorageSourceText(ctx, sqlcstore.SetStorageSourceTextParams{Value: value, Code: code, Actor: actorID(ctx)})
	case "operation":
		// operation.* has no owning table: Chinese is stored in sys_translation
		// itself, so the source edit updates the zh row directly.
		return r.queries.SetOperationSourceText(ctx, sqlcstore.SetOperationSourceTextParams{Value: value, Code: "operation." + code, Actor: actorID(ctx)})
	case "dicttype":
		// Legacy key space (dicttype.<code>). Kept so older installations can
		// still resolve their rows; new seeds use dict.<code> below.
		return r.queries.SetDictTypeSourceText(ctx, sqlcstore.SetDictTypeSourceTextParams{Value: value, Code: code, Actor: actorID(ctx)})
	case "dict":
		// dict.<type code> addresses the dictionary type's name; dict.<type
		// code>.<value> addresses one item label. Type codes are dot-free, so
		// the first dot (when present) separates them from an item value that
		// may itself contain dots.
		dot := strings.Index(code, ".")
		if dot < 0 {
			return r.queries.SetDictTypeSourceText(ctx, sqlcstore.SetDictTypeSourceTextParams{Value: value, Code: code, Actor: actorID(ctx)})
		}
		if dot == 0 || dot == len(code)-1 {
			return 0, ErrUnknownCode
		}
		return r.queries.SetDictItemSourceText(ctx, sqlcstore.SetDictItemSourceTextParams{
			Value: value, TypeCode: code[:dot], ItemValue: code[dot+1:], Actor: actorID(ctx),
		})
	}
	return 0, ErrUnknownCode
}

// SetSourceText writes the source-language text of one preset entity back into
// the table that owns it, which is how the translation page edits Chinese:
// the owning column is the source, so sys_translation never holds a zh row.
func (r *AuthRepository) SetSourceText(ctx context.Context, translationCode, value string) error {
	namespace, code, remark, ok := splitTranslationKey(translationCode)
	if !ok {
		return ErrUnknownCode
	}
	affected, err := r.writeSourceText(ctx, namespace, code, value, remark)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrSourceEntityNotFound
	}
	return nil
}

// PresetSourceRow is what the owning table holds for one preset entity: the
// code its codes are built from and the source-language text of its
// translatable columns.
type PresetSourceRow struct {
	Code   string
	Name   string
	Remark string
}

// PresetSourceRow reads the row a preset save is about to rewrite. namespace is
// the owning table (menu covers permission buttons too); an id that no longer
// exists reports ErrSourceEntityNotFound.
func (r *AuthRepository) PresetSourceRow(ctx context.Context, namespace string, id uint64) (PresetSourceRow, error) {
	row, err := r.queries.GetPresetSourceRow(ctx, sqlcstore.GetPresetSourceRowParams{
		Namespace: namespace,
		ID:        int64(id),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return PresetSourceRow{}, ErrSourceEntityNotFound
	}
	if err != nil {
		return PresetSourceRow{}, err
	}
	return PresetSourceRow{Code: row.Code, Name: row.Source, Remark: row.Remark}, nil
}

// RekeyEntityTranslations carries the translation records of one entity over
// when the code its code is built from changes. Keys whose destination
// is already taken are left behind rather than colliding.
func (r *AuthRepository) RekeyEntityTranslations(ctx context.Context, oldKey, newKey string) error {
	if oldKey == newKey {
		return nil
	}
	_, err := r.queries.RekeyTranslations(ctx, sqlcstore.RekeyTranslationsParams{
		OldKey: oldKey, NewKey: newKey, Actor: actorID(ctx),
	})
	if err == nil {
		r.translationCache.clear()
	}
	return err
}

// TranslationsByKey loads preset-data translations for one language, keyed by
// code. Chinese is the default language and lives in the owning tables'
// text columns, so callers only query for non-default languages.
//
// The whole set for a language is cached in-process and filtered here:
// localizePreset asks for a few hundred keys on nearly every list response,
// and one cached map beats a keyed query per request. Writes clear the cache,
// so a fresh edit shows up immediately.
func (r *AuthRepository) TranslationsByKey(ctx context.Context, lang string, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	values, ok := r.translationCache.get(lang)
	if !ok {
		rows, err := r.queries.ListAllVisibleTranslations(ctx, lang)
		if err != nil {
			return nil, err
		}
		values = make(map[string]string, len(rows))
		for _, row := range rows {
			values[row.Code] = row.Value
		}
		r.translationCache.put(lang, values)
	}
	for _, key := range keys {
		if value, hit := values[key]; hit {
			out[key] = value
		}
	}
	return out, nil
}

// TranslationRow is one editable translation record shown on the translation
// management page: the translated value plus the Chinese source text it is
// derived from.
type TranslationRow struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Source    string `json:"source"`
	Value     string `json:"value"`
	Lang      string `json:"lang"`
	UpdatedAt string `json:"updatedAt"`
	// Stale and StaleLangs are kept as always-false / empty for older callers.
	// source_hash was removed in migration 043, so there is no stored digest
	// to compare against any more.
	Stale bool `json:"stale,omitempty"`
	// Values holds the visible translation of every registered target language
	// for this entity, in the order the caller asked for. Value / Lang above
	// still name the primary target for compatibility.
	Values     map[string]string `json:"values,omitempty"`
	StaleLangs map[string]bool   `json:"staleLangs,omitempty"`
}

// ListTranslations returns one page of translation records with the Chinese
// source text joined in for display. An empty lang lists every language.
func (r *AuthRepository) ListTranslations(ctx context.Context, lang, keyword string, page, pageSize int) ([]TranslationRow, int64, error) {
	pattern := translationPattern(keyword)
	rows, err := r.queries.ListTranslationRows(ctx, sqlcstore.ListTranslationRowsParams{
		Lang:       lang,
		Keyword:    pattern,
		PageSize:   int32(pageSize),
		PageOffset: int32((page - 1) * pageSize),
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := r.queries.CountTranslationRows(ctx, sqlcstore.CountTranslationRowsParams{
		Lang:    lang,
		Keyword: pattern,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]TranslationRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, TranslationRow{
			ID:        row.ID,
			Code:      row.Code,
			Source:    row.Source,
			Value:     row.Value,
			Lang:      row.Lang,
			UpdatedAt: row.UpdatedAt.Format("2006-01-02 15:04:05"),
		})
	}
	return items, total, nil
}

// ListSourceTranslations returns one page of preset entities in the source
// language: each row carries the owning table's text as its value, so the
// translation page lists Chinese records exactly like it lists the translated
// ones. These rows are edited through SetSourceText, not sys_translation, so
// the generated id is a display key only. An empty namespace lists every
// namespace; a non-empty one must already have been normalised by the caller.
func (r *AuthRepository) ListSourceTranslations(ctx context.Context, keyword, namespace string, page, pageSize int) ([]TranslationRow, int64, error) {
	rows, err := r.sourceEntities(ctx, sqlcstore.ListSourceEntitiesParams{
		Keyword:    translationPattern(keyword),
		Namespace:  strings.TrimSpace(namespace),
		Status:     "all",
		PageSize:   int32(pageSize),
		PageOffset: int32((page - 1) * pageSize),
	})
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if len(rows) > 0 {
		total = int64(rows[0].Total)
	}
	items := make([]TranslationRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, TranslationRow{
			ID:        int64(row.ID),
			Code:      row.Code,
			Source:    row.Source,
			Value:     row.Value,
			Lang:      row.Lang,
			UpdatedAt: row.UpdatedAt.Format("2006-01-02 15:04:05"),
		})
	}
	return items, total, nil
}

// ListEntityTranslations is what the translation page lists: one row per preset
// entity, carrying the Chinese text its owning table holds and, next to it, the
// translation in lang. Both columns are editable in one save, so the page never
// depends on the interface language to decide what it is editing.
//
// Rows whose translation is missing keep an empty Value instead of dropping out
// of the list — otherwise a Chinese-only entity could never be given an English
// text from this page. The id stays the display key ListSourceEntities
// generates: an edit is addressed by code, never by id. namespace is the
// same prefix filter ListSourceEntities applies; empty means all namespaces.
// sourceEntities reads the preset-entity catalog through the platform identity.
// The view joins RLS-protected dictionary tables and the translation page has
// no tenant session, so the application role would filter every dictionary row
// out. Other translation reads stay on the tenant-bound pool.
func (r *AuthRepository) sourceEntities(ctx context.Context, params sqlcstore.ListSourceEntitiesParams) ([]sqlcstore.ListSourceEntitiesRow, error) {
	return sqlcstore.New(r.platformHandle()).ListSourceEntities(ctx, params)
}

func (r *AuthRepository) ListEntityTranslations(ctx context.Context, lang, status, keyword, namespace string, page, pageSize int) ([]TranslationRow, int64, error) {
	rows, err := r.sourceEntities(ctx, sqlcstore.ListSourceEntitiesParams{
		Keyword:    translationPattern(keyword),
		Namespace:  strings.TrimSpace(namespace),
		Status:     status,
		Lang:       lang,
		PageSize:   int32(pageSize),
		PageOffset: int32((page - 1) * pageSize),
	})
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if len(rows) > 0 {
		total = int64(rows[0].Total)
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, row.Code)
	}
	details, err := r.queries.ListTranslationDetails(ctx, sqlcstore.ListTranslationDetailsParams{
		Lang:    lang,
		Column2: keys,
	})
	if err != nil {
		return nil, 0, err
	}
	stored := make(map[string]sqlcstore.ListTranslationDetailsRow, len(details))
	for _, row := range details {
		stored[row.Code] = row
	}
	items := make([]TranslationRow, 0, len(rows))
	for _, row := range rows {
		value := ""
		if detail, ok := stored[row.Code]; ok {
			value = detail.Value
		}
		items = append(items, TranslationRow{
			ID:        int64(row.ID),
			Code:      row.Code,
			Source:    row.Source,
			Value:     value,
			Lang:      lang,
			UpdatedAt: row.UpdatedAt.Format("2006-01-02 15:04:05"),
		})
	}
	return items, total, nil
}

// ListEntityTranslationsForLanguages is the management page's list: one row per
// preset entity, carrying the Chinese source and a value for every registered
// target language, in registration order. The page shows all languages side by
// side, so the caller passes pkg/i18n.TargetLanguages() rather than picking a
// single language; Value/Lang in each row still name the primary target for
// clients that only understand one column.
//
// Details reuse the existing ListTranslationDetails query once per language —
// no new SQL is needed, and the visible-scope / staleness rules stay identical
// to the single-language list above.
func (r *AuthRepository) ListEntityTranslationsForLanguages(ctx context.Context, langs []string, status, keyword, namespace string, page, pageSize int) ([]TranslationRow, int64, error) {
	primaryLang := ""
	if len(langs) > 0 {
		primaryLang = langs[0]
	}
	rows, err := r.sourceEntities(ctx, sqlcstore.ListSourceEntitiesParams{
		Keyword:    translationPattern(keyword),
		Namespace:  strings.TrimSpace(namespace),
		Status:     status,
		Lang:       primaryLang,
		PageSize:   int32(pageSize),
		PageOffset: int32((page - 1) * pageSize),
	})
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if len(rows) > 0 {
		total = int64(rows[0].Total)
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, row.Code)
	}
	valuesByLang := make(map[string]map[string]string, len(langs))
	for _, lang := range langs {
		details, err := r.queries.ListTranslationDetails(ctx, sqlcstore.ListTranslationDetailsParams{
			Lang:    lang,
			Column2: keys,
		})
		if err != nil {
			return nil, 0, err
		}
		valuesByLang[lang] = make(map[string]string, len(details))
		for _, detail := range details {
			valuesByLang[lang][detail.Code] = detail.Value
		}
	}
	primary := ""
	if len(langs) > 0 {
		primary = langs[0]
	}
	items := make([]TranslationRow, 0, len(rows))
	for _, row := range rows {
		values := make(map[string]string, len(langs))
		for _, lang := range langs {
			values[lang] = valuesByLang[lang][row.Code]
		}
		items = append(items, TranslationRow{
			ID:        int64(row.ID),
			Code:      row.Code,
			Source:    row.Source,
			Value:     valuesByLang[primary][row.Code],
			Lang:      primary,
			UpdatedAt: row.UpdatedAt.Format("2006-01-02 15:04:05"),
			Values:    values,
		})
	}
	return items, total, nil
}

// TranslationCandidate is a preset entity that still lacks a translation in
// the requested language; it is what the "new translation" form offers.
type TranslationCandidate struct {
	Code   string `json:"code"`
	Source string `json:"source"`
}

// UntranslatedEntities lists preset entities without a translation in lang.
func (r *AuthRepository) UntranslatedEntities(ctx context.Context, lang, keyword string) ([]TranslationCandidate, error) {
	rows, err := r.queries.ListUntranslatedEntities(ctx, sqlcstore.ListUntranslatedEntitiesParams{
		Lang:    lang,
		Column2: translationPattern(keyword),
	})
	if err != nil {
		return nil, err
	}
	items := make([]TranslationCandidate, 0, len(rows))
	for _, row := range rows {
		items = append(items, TranslationCandidate{Code: row.Code, Source: row.Source})
	}
	return items, nil
}

// PresetEntityExists reports whether code addresses a row of the preset
// catalog. The CSV import refuses orphans instead of recreating keys that no
// page can show.
func (r *AuthRepository) PresetEntityExists(ctx context.Context, translationCode string) bool {
	_, err := r.queries.GetPresetSourceText(ctx, translationCode)
	return err == nil
}

// CreateTranslation inserts (or refreshes) the translation of one entity.
// Saving is also the restore path for a code deleted from the management page:
// the tombstone is cleared in the same transaction, so the code appears again
// only when it really has a translation.
func (r *AuthRepository) CreateTranslation(ctx context.Context, translationCode, lang, value string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlcstore.New(tx)
	if err := q.CreateTranslation(ctx, sqlcstore.CreateTranslationParams{
		Code:      translationCode,
		Lang:      lang,
		Value:     value,
		CreatedBy: actorID(ctx),
	}); err != nil {
		return err
	}
	if err := q.UnhideTranslationCode(ctx, translationCode); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.translationCache.clear()
	return nil
}

// ErrTranslationNotFound is returned when the record addressed by an edit no
// longer exists.
var ErrTranslationNotFound = errors.New("translation not found")

// ErrTranslationConflict is returned when an edit moves a record to a language
// the same entity already has a translation in.
var ErrTranslationConflict = errors.New("translation already exists for this language")

// UpdateTranslation rewrites one translation record, including its language,
// so a record filed under the wrong language is a normal edit. An empty value
// removes the record instead, so the entity falls back to its Chinese source.
// Translations are global, so the row is edited in place.
func (r *AuthRepository) UpdateTranslation(ctx context.Context, id int64, lang, value string) error {
	if value == "" {
		removed, err := r.queries.DeleteTranslationByID(ctx, id)
		if err != nil {
			return err
		}
		if removed == 0 {
			return ErrTranslationNotFound
		}
		r.translationCache.clear()
		return nil
	}
	current, err := r.queries.GetTranslationByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTranslationNotFound
	}
	if err != nil {
		return err
	}
	if current.Lang != lang {
		// Moving to another language must not silently overwrite the
		// translation that already lives there.
		occupant, err := r.queries.TranslationExists(ctx, sqlcstore.TranslationExistsParams{
			Code: current.Code,
			Lang: lang,
		})
		switch {
		case err == nil && occupant != id:
			return ErrTranslationConflict
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		}
	}
	affected, err := r.queries.UpdateTranslation(ctx, sqlcstore.UpdateTranslationParams{
		ID:        id,
		Lang:      lang,
		Value:     value,
		UpdatedBy: actorID(ctx),
	})
	if err != nil {
		// A racing insert can still win the unique constraint.
		if errors.Is(wrapDuplicate(err), ErrDuplicateEntry) {
			return ErrTranslationConflict
		}
		return err
	}
	if affected == 0 {
		return ErrTranslationNotFound
	}
	// An operator can still be looking at a drawer opened before another tab
	// deleted the code. Saving it is an explicit restore, so bring it back.
	if err := r.queries.UnhideTranslationCode(ctx, current.Code); err != nil {
		return err
	}
	r.translationCache.clear()
	return nil
}

// DeleteTranslationForEntity drops an entity's translation in lang and reports
// whether a record was removed. Clearing a text is how the entity falls back to
// its source language, so the save path ignores the flag — deleting nothing
// there is a normal save, not a failure. The delete endpoint reads it instead:
// with rows identified by entity key, a no-op would otherwise answer "ok" for
// a translation that is not there.
func (r *AuthRepository) DeleteTranslationForEntity(ctx context.Context, translationCode, lang string) (bool, error) {
	count, err := r.queries.DeleteTranslation(ctx, sqlcstore.DeleteTranslationParams{
		Code: translationCode,
		Lang: lang,
	})
	if err != nil {
		return false, err
	}
	if count > 0 {
		r.translationCache.clear()
	}
	return count > 0, nil
}

// DeleteAllTranslationsForEntity drops every language's translation of one
// entity in a single statement and reports how many rows were removed. The
// management page deletes an entity row, not one language cell, so a language
// that is no longer registered must not survive as an invisible orphan.
func (r *AuthRepository) DeleteAllTranslationsForEntity(ctx context.Context, translationCode string) (int64, error) {
	removed, err := r.queries.DeleteTranslationsForEntity(ctx, translationCode)
	if err != nil {
		return 0, err
	}
	if removed > 0 {
		r.translationCache.clear()
	}
	return removed, nil
}

// DeleteAndHideTranslationsForEntity is the management page's delete: clear
// every language of the code and hide it from the list in one transaction.
// The preset entity that owns the Chinese source is deliberately untouched —
// the tombstone only removes the row from translation views until a new
// translation is saved for the same code.
func (r *AuthRepository) DeleteAndHideTranslationsForEntity(ctx context.Context, translationCode string) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlcstore.New(tx)
	removed, err := q.DeleteTranslationsForEntity(ctx, translationCode)
	if err != nil {
		return 0, err
	}
	if err := q.HideTranslationCode(ctx, translationCode); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	r.translationCache.clear()
	return removed, nil
}

// PurgeOrphanTranslations deletes the caller's translation rows whose entity
// is no longer in v_preset_entity (deleted preset data, or a code change that
// bypassed the rekey) and reports how many were removed. Orphans are invisible
// everywhere else — every list joins the catalog — so this is the only way to
// reclaim them.
func (r *AuthRepository) PurgeOrphanTranslations(ctx context.Context) (int64, error) {
	removed, err := r.queries.PurgeOrphanTranslations(ctx)
	if err != nil {
		return 0, err
	}
	if removed > 0 {
		r.translationCache.clear()
	}
	return removed, nil
}

// TranslationStat is one target language's completion picture on the
// translation page: how many preset entities exist, how many of them have a
// visible translation in that language, and how many of those are stale.
type TranslationStat struct {
	Lang       string `json:"lang"`
	Total      int64  `json:"total"`
	Translated int64  `json:"translated"`
	Stale      int64  `json:"stale"`
}

// PresetTranslationStats reports per-language completion over the visible
// scope. Languages with no rows are absent from the result; the caller merges
// against the registered target languages.
func (r *AuthRepository) PresetTranslationStats(ctx context.Context) ([]TranslationStat, error) {
	total, err := r.queries.CountPresetEntities(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.queries.PresetTranslationStats(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]TranslationStat, 0, len(rows))
	for _, row := range rows {
		items = append(items, TranslationStat{
			Lang: row.Lang, Total: int64(total),
			Translated: int64(row.Translated), Stale: int64(row.Stale),
		})
	}
	return items, nil
}

// translateCacheTTL bounds how long a machine translation lives in the
// database. Providers improve their wording over time; 90 days keeps the quota
// savings without freezing a translation forever.
const translateCacheTTL = 90 * 24 * time.Hour

// LookupTranslateCache serves the translate client's persistent cache. A miss
// (expired or absent) is reported as not-found; the caller then asks a
// provider. Errors are swallowed on purpose: the cache is an optimisation, and
// a database hiccup must not turn into a failed translation request.
func (r *AuthRepository) LookupTranslateCache(ctx context.Context, key string) (string, bool) {
	text, err := r.queries.GetTranslateCache(ctx, key)
	if err != nil {
		return "", false
	}
	return text, true
}

// SaveTranslateCache stores one machine translation for reuse across restarts
// and replicas, and opportunistically prunes expired rows so the table stays
// bounded without a scheduled job.
func (r *AuthRepository) SaveTranslateCache(ctx context.Context, key, from, to, text, provider, result string) error {
	if err := r.queries.PutTranslateCache(ctx, sqlcstore.PutTranslateCacheParams{
		CacheKey:   key,
		SourceLang: from,
		TargetLang: to,
		SourceText: text,
		ResultText: result,
		Provider:   provider,
		ExpiresAt:  time.Now().Add(translateCacheTTL),
	}); err != nil {
		return err
	}
	_, _ = r.queries.PruneTranslateCache(ctx)
	return nil
}
