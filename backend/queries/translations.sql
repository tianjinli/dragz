-- name: ListTranslationsByKey :many
-- Runtime lookups: one row per (code, lang). Translations are global —
-- there is no scope or inherited copy to collapse.
SELECT code::text AS code, value
FROM sys_translation
WHERE lang = $1 AND code = ANY($2::text[]);

-- name: UpsertTranslationIfAbsent :exec
-- Seed-time insert only: an administrator-edited translation must never be
-- clobbered by the compiled-in default. A code the operator deleted from the
-- page carries a tombstone; seeding it again would resurrect a row the list
-- deliberately hides, so the seed leaves those alone.
INSERT INTO sys_translation (code, lang, value)
SELECT sqlc.arg(code)::text, sqlc.arg(lang)::text, sqlc.arg(value)::text
WHERE NOT EXISTS (
    SELECT 1 FROM sys_translation_hidden_code h WHERE h.code = sqlc.arg(code)::text
  )
ON CONFLICT (code, lang) DO NOTHING;

-- name: ListTranslationRows :many
-- Translation records joined to their Chinese source, for clients that still
-- read one language at a time. Every row is validated against v_preset_entity.
SELECT t.id, t.code::text AS code,
       e.source::text AS source, t.value, t.lang, t.updated_at
FROM sys_translation t
JOIN v_preset_entity e ON e.code = t.code
WHERE NOT EXISTS (
    SELECT 1 FROM sys_translation_hidden_code h WHERE h.code = t.code
  )
  AND (sqlc.arg(lang)::text = '' OR t.lang = sqlc.arg(lang))
  AND (
    sqlc.arg(keyword)::text = ''
    OR t.code ILIKE sqlc.arg(keyword)::text
    OR e.source ILIKE sqlc.arg(keyword)::text
    OR t.value ILIKE sqlc.arg(keyword)::text
  )
ORDER BY t.code, t.lang
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: CountTranslationRows :one
SELECT count(*)
FROM sys_translation t
JOIN v_preset_entity e ON e.code = t.code
WHERE NOT EXISTS (
    SELECT 1 FROM sys_translation_hidden_code h WHERE h.code = t.code
  )
  AND (sqlc.arg(lang)::text = '' OR t.lang = sqlc.arg(lang))
  AND (
    sqlc.arg(keyword)::text = ''
    OR t.code ILIKE sqlc.arg(keyword)::text
    OR e.source ILIKE sqlc.arg(keyword)::text
    OR t.value ILIKE sqlc.arg(keyword)::text
  );

-- name: ListUntranslatedEntities :many
-- Preset entities that have no translation in the given language; these are
-- the choices offered by the "new translation" form. A code deleted from the
-- page stays here on purpose: saving it again is how the operator restores
-- it to the list. Its old source text, however, is deliberately not offered:
-- deleting the row means the operator starts with a blank Chinese field
-- instead of silently carrying the pre-delete wording into the new record.
SELECT e.code::text AS code,
       CASE WHEN EXISTS (
         SELECT 1 FROM sys_translation_hidden_code h WHERE h.code = e.code
       ) THEN ''::text ELSE e.source::text END AS source
FROM v_preset_entity e
WHERE NOT EXISTS (
    SELECT 1 FROM sys_translation t
    WHERE t.code = e.code AND t.lang = $1
  )
  AND ($2::text = '' OR e.code ILIKE $2::text OR e.source ILIKE $2::text)
ORDER BY e.code
LIMIT 200;

-- name: ListSourceEntities :many
-- The translation page lists one row per preset entity: the Chinese text its
-- owning table holds plus a translation value per target language (joined in
-- store). `id` is a display key only — a source edit is addressed by entity
-- key. The window count serves both the page and its total, including the
-- status filter below. namespace filters by code prefix; empty means
-- all. status is all / translated / untranslated, evaluated against lang (the
-- primary target), so the total stays consistent with the visible page.
SELECT e.code::text AS code,
       e.source::text AS source,
       e.source::text AS value,
       'zh'::text AS lang,
       e.updated_at,
       (1000000000000000 + ROW_NUMBER() OVER (ORDER BY e.code))::bigint AS id,
       COUNT(*) OVER ()::bigint AS total
FROM v_preset_entity e
WHERE NOT EXISTS (
    SELECT 1 FROM sys_translation_hidden_code h WHERE h.code = e.code
  )
  AND (sqlc.arg(keyword)::text = ''
       OR e.code ILIKE sqlc.arg(keyword)::text
       OR e.source ILIKE sqlc.arg(keyword)::text)
  AND (sqlc.arg(namespace)::text = ''
       OR e.code LIKE sqlc.arg(namespace)::text || '.%')
  AND (
    sqlc.arg(status)::text = 'all'
    OR (
      sqlc.arg(status)::text = 'translated'
      AND EXISTS (
        SELECT 1 FROM sys_translation t
        WHERE t.code = e.code AND t.lang = sqlc.arg(lang)::text
          AND btrim(t.value) <> ''
      )
    )
    OR (
      sqlc.arg(status)::text = 'untranslated'
      AND NOT EXISTS (
        SELECT 1 FROM sys_translation t
        WHERE t.code = e.code AND t.lang = sqlc.arg(lang)::text
          AND btrim(t.value) <> ''
      )
    )
  )
ORDER BY e.code
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- ---- source-language write-back -------------------------------------------
-- The source language lives in the owning table, so editing it on the
-- translation page updates that column. One query per namespace is what
-- store.(*AuthRepository).writeSourceText dispatches to; adding a translatable
-- entity means a UNION in v_preset_entity plus one case there.

-- name: SetMenuSourceText :execrows
-- Covers both menu.<code> and perm.<code>: sys_menu.code is unique across
-- pages and buttons, so one key addresses exactly one row.
UPDATE sys_menu SET name = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE code = sqlc.arg(code) AND deleted_at IS NULL;

-- name: SetRoleSourceText :execrows
UPDATE sys_role SET name = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE code = sqlc.arg(code) AND deleted_at IS NULL;

-- name: SetRoleSourceRemark :execrows
UPDATE sys_role SET remark = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE code = sqlc.arg(code) AND deleted_at IS NULL;

-- name: SetDepartmentSourceText :execrows
UPDATE sys_department SET name = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE code = sqlc.arg(code) AND deleted_at IS NULL;

-- name: SetPositionSourceText :execrows
UPDATE sys_position SET name = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE code = sqlc.arg(code) AND deleted_at IS NULL;

-- name: SetPositionSourceRemark :execrows
UPDATE sys_position SET remark = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE code = sqlc.arg(code) AND deleted_at IS NULL;

-- name: SetJobSourceText :execrows
-- A job's translation key is job.<row id>; the row id is its only identity.
UPDATE sys_scheduled_job SET name = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE id = sqlc.arg(id)::bigint AND deleted_at IS NULL;

-- name: SetStorageSourceText :execrows
-- storage_type carries no UNIQUE constraint, so the storage.<type> key
-- addresses the oldest live row of that type; a duplicate type keeps its own
-- name rather than being renamed behind the administrator's back.
UPDATE sys_storage_config SET name = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE id = (
  SELECT MIN(sc.id) FROM sys_storage_config sc
  WHERE sc.storage_type = sqlc.arg(code) AND sc.deleted_at IS NULL
);

-- name: SetOperationSourceText :execrows
-- operation.* keys have no owning table, so their Chinese source lives in
-- sys_translation itself. Editing Chinese on the translation page updates the
-- zh row and never touches the English one.
UPDATE sys_translation SET value = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE code = sqlc.arg(code) AND lang = 'zh';

-- name: SetDictTypeSourceText :execrows
-- The dicttype.<code> key addresses the dictionary type of the caller's
-- tenant (row-level security scopes the read); renaming writes the label back
-- into the owning column so Chinese stays the source of truth.
UPDATE sys_dict_type SET name = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE code = sqlc.arg(code) AND deleted_at IS NULL;

-- name: SetDictItemSourceText :execrows
-- The dict.<type code>.<value> key addresses one item of the named type.
-- The value half of the key is the item's business value, not a code, so the
-- lookup goes through the owning type instead of a rekey.
UPDATE sys_dict_item SET label = sqlc.arg(value), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE dict_type_id = (
    SELECT id FROM sys_dict_type
    WHERE code = sqlc.arg(type_code) AND deleted_at IS NULL
  )
  AND value = sqlc.arg(item_value) AND deleted_at IS NULL;

-- name: RekeyDictTranslationsByPrefix :execrows
-- A dictionary type's code is the prefix of every item key
-- (dict.<code>.<value>), so renaming a type moves all of them at once. Keys
-- whose destination is already taken are left behind, matching
-- RekeyTranslations. The prefix compare is left() rather than LIKE so a code
-- containing _ or % (legal since codes are snake_case) cannot over-match.
UPDATE sys_translation AS tr SET code = sqlc.arg(new_prefix) || substring(tr.code from length(sqlc.arg(old_prefix))::int + 1), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE left(tr.code, length(sqlc.arg(old_prefix))::int) = sqlc.arg(old_prefix)
  AND NOT EXISTS (
    SELECT 1 FROM sys_translation occupied
    WHERE occupied.code = sqlc.arg(new_prefix) || substring(tr.code from length(sqlc.arg(old_prefix))::int + 1)
      AND occupied.lang = tr.lang
  );

-- name: RekeyTranslations :many
-- A translation record belongs to the entity, not to its code, so editing a
-- code carries the records over instead of orphaning them (an orphaned key is
-- invisible: every list joins v_preset_entity). Rows whose destination is
-- already taken are left alone rather than violating the unique (code,
-- lang) key.
UPDATE sys_translation AS tr SET code = sqlc.arg(new_key), updated_at = NOW(), updated_by = sqlc.arg(actor)
WHERE tr.code = sqlc.arg(old_key)
  AND NOT EXISTS (
    SELECT 1 FROM sys_translation occupied
    WHERE occupied.code = sqlc.arg(new_key)
      AND occupied.lang = tr.lang
  )
RETURNING tr.code::text AS code;

-- name: GetPresetSourceRow :one
-- The row a preset save is about to rewrite: its current code and source text,
-- addressed by owning table and id. A save made in a target language keeps this
-- text in the column and files what the operator typed in sys_translation, and
-- a code edit moves the entity's records from the code above.
SELECT code, source, remark FROM v_preset_source_row
WHERE namespace = sqlc.arg(namespace) AND id = sqlc.arg(id);

-- name: CreateTranslation :exec
-- Administrator-created translation; a conflict refreshes the value so the
-- create form is safe to retry. Translations are global: one row per
-- (code, lang).
INSERT INTO sys_translation (code, lang, value, created_by, updated_by)
VALUES ($1, $2, $3, $4, $4)
ON CONFLICT (code, lang) DO UPDATE
SET value = EXCLUDED.value, updated_at = NOW(), updated_by = EXCLUDED.updated_by;

-- name: UpdateTranslation :execrows
-- Edits write straight through to sys_translation: every reader picks the new
-- value up immediately. The language can change too; the caller checks that
-- (code, lang) is still free first.
UPDATE sys_translation
SET lang = $2, value = $3, updated_at = NOW(), updated_by = $4
WHERE id = $1;

-- name: GetTranslationByID :one
SELECT id, code::text AS code, lang, value FROM sys_translation WHERE id = $1;

-- name: TranslationExists :one
-- Reports the id already occupying (code, lang), so an edit can explain the
-- collision instead of hitting the unique constraint.
SELECT id FROM sys_translation
WHERE code = $1 AND lang = $2;

-- name: DeleteTranslationByID :execrows
-- Clearing a text deletes its record, so the row count tells an edit apart from
-- a no-op: zero means the record was already gone.
DELETE FROM sys_translation WHERE id = $1;

-- name: DeleteTranslation :execrows
-- Drops one entity's translation in one language. The count is returned so a
-- delete addressed by code can answer 404 instead of "ok" for a row that does
-- not exist; the save path ignores it, because clearing an already-empty
-- language is a normal save.
DELETE FROM sys_translation
WHERE code = $1 AND lang = $2;

-- name: DeleteTranslationsForEntity :execrows
-- Drops every translation of one entity, whatever language it was filed under.
-- The management page lists one row per entity rather than one row per
-- language, so its delete action must not leave other languages behind —
-- including Chinese locales (zh, zh-CN, zhCN, zh-Hans, zh-TW) and copies that
-- kept the locale in the code itself. Codes no longer registered in pkg/i18n
-- go too.
DELETE FROM sys_translation
WHERE code = $1
   OR code IN (
        $1 || '.zh',
        $1 || '.zh-CN',
        $1 || '.zhCN',
        $1 || '.zh-Hans',
        $1 || '.zh-Hant',
        $1 || '.zh-TW'
      );

-- name: HideTranslationCode :exec
-- Deleting a code hides it from the management list without touching the
-- preset entity the Chinese source comes from. Repeated deletes are harmless.
INSERT INTO sys_translation_hidden_code (code)
VALUES ($1)
ON CONFLICT (code) DO NOTHING;

-- name: UnhideTranslationCode :exec
-- Saving a translation for a hidden code is an explicit restore: the code
-- returns to the list at the moment it has a translation again.
DELETE FROM sys_translation_hidden_code
WHERE code = $1;

-- ---- stats, orphan cleanup and caches (migrations 041, 043) ----------------

-- name: ListTranslationDetails :many
-- The stored value for one language, used for staleness-free lookups. There is
-- no source hash any more: the list shows the owning table's current Chinese
-- text next to the translation.
SELECT code::text AS code, value
FROM sys_translation
WHERE lang = $1 AND code = ANY($2::text[]);

-- name: ListAllVisibleTranslations :many
-- The whole set for one language, for the in-process translation cache
-- (store.translationCache). localizePreset reads a few hundred keys per
-- request; serving them from one cached map beats a keyed query each time.
SELECT code::text AS code, value
FROM sys_translation
WHERE lang = $1
  AND NOT EXISTS (
    SELECT 1 FROM sys_translation_hidden_code h WHERE h.code = sys_translation.code
  );

-- name: GetPresetSourceText :one
-- The source text one entity key currently has, straight from the catalog.
-- A key that is not (or no longer) in v_preset_entity answers no rows, and the
-- caller leaves the hash-free write alone.
SELECT source::text AS source
FROM v_preset_entity
WHERE code = $1;

-- name: PurgeOrphanTranslations :execrows
-- Orphans are invisible everywhere (every list joins v_preset_entity) but keep
-- occupying (code, lang) slots and the unique key. Translations are global,
-- so a purge clears them for the whole installation.
DELETE FROM sys_translation
WHERE NOT EXISTS (
  SELECT 1 FROM v_preset_entity e WHERE e.code = sys_translation.code
);

-- name: PresetTranslationStats :many
-- Per-language completion: how many preset entities have a translation. The
-- stale column stays at zero for API compatibility; source_hash is gone.
SELECT t.lang,
       count(*)::bigint AS translated,
       0::bigint AS stale
FROM sys_translation t
JOIN v_preset_entity e ON e.code = t.code
WHERE NOT EXISTS (
  SELECT 1 FROM sys_translation_hidden_code h WHERE h.code = t.code
)
GROUP BY t.lang;

-- name: CountPresetEntities :one
-- The denominator of the completion ratio PresetTranslationStats reports.
-- Hidden codes are excluded so the ratio matches the rows the page shows.
SELECT count(*)::bigint
FROM v_preset_entity e
WHERE NOT EXISTS (
  SELECT 1 FROM sys_translation_hidden_code h WHERE h.code = e.code
);

-- ---- persistent machine-translation cache (sys_translate_cache) ------------

-- name: GetTranslateCache :one
SELECT result_text FROM sys_translate_cache
WHERE cache_key = $1 AND expires_at > NOW();

-- name: PutTranslateCache :exec
INSERT INTO sys_translate_cache
  (cache_key, source_lang, target_lang, source_text, result_text, provider, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (cache_key) DO UPDATE
SET result_text = EXCLUDED.result_text, provider = EXCLUDED.provider,
    expires_at = EXCLUDED.expires_at;

-- name: PruneTranslateCache :execrows
DELETE FROM sys_translate_cache WHERE expires_at < NOW();
