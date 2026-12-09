-- name: CreateDictionaryType :one
INSERT INTO sys_dict_type (code, name, display_type, enabled, remark, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $6)
RETURNING id;

-- name: UpdateDictionaryType :execrows
UPDATE sys_dict_type SET code = $1, name = $2, display_type = $3, enabled = $4, remark = $5,
  updated_by = $6
WHERE id = $7 AND deleted_at IS NULL;

-- name: GetDictionaryTypeDeleteChecks :one
SELECT d.is_system,
  (SELECT COUNT(*) FROM sys_dict_item WHERE dict_type_id = d.id AND deleted_at IS NULL) AS item_count
FROM sys_dict_type d
WHERE d.id = $1 AND d.deleted_at IS NULL;

-- name: SoftDeleteDictionaryType :execrows
UPDATE sys_dict_type SET deleted_at = NOW(), enabled = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListDictionaryItems :many
SELECT id, dict_type_id, label, value, color, css_class, sort, enabled,
  is_default, remark, created_at
FROM sys_dict_item
WHERE dict_type_id = $1 AND deleted_at IS NULL
ORDER BY sort, id;

-- name: ListEnabledDictionaryItems :many
SELECT id, dict_type_id, label, value, color, css_class, sort, enabled,
  is_default, remark, created_at
FROM sys_dict_item
WHERE dict_type_id = $1 AND deleted_at IS NULL AND enabled = TRUE
ORDER BY sort, id;

-- name: GetDictionaryTypeIDByCode :one
SELECT id FROM sys_dict_type
WHERE code = $1 AND enabled = TRUE AND deleted_at IS NULL;

-- name: GetDictionaryTypeByCode :one
-- Business pages read a dictionary by code (no dict permission), and the type's
-- display_type decides which control the value is rendered with.
SELECT id, code, name, display_type, enabled, is_system, remark
FROM sys_dict_type
WHERE code = $1 AND enabled = TRUE AND deleted_at IS NULL;

-- name: CreateDictionaryItem :one
INSERT INTO sys_dict_item
  (dict_type_id, label, value, color, css_class, sort, enabled, is_default, remark,
   created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)
RETURNING id;

-- name: UpdateDictionaryItem :execrows
UPDATE sys_dict_item SET label = $1, value = $2, color = $3,
  css_class = $4, sort = $5, enabled = $6, is_default = $7, remark = $8, updated_by = $9
WHERE id = $10 AND deleted_at IS NULL;

-- name: ClearDictionaryDefault :execrows
-- Step one of the two-step default switch (see uk_dict_item_default): drop
-- every default flag in the type before the new one is written, so the
-- immediate partial unique index is never tripped mid-statement. Runs in the
-- caller's transaction; dictionaries are global, so no tenant filter applies.
UPDATE sys_dict_item SET is_default = FALSE, updated_at = NOW()
WHERE dict_type_id = $1 AND is_default = TRUE AND deleted_at IS NULL;

-- name: SoftDeleteDictionaryItem :execrows
UPDATE sys_dict_item SET deleted_at = NOW(), enabled = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetDictionaryTypeByID :one
SELECT id, code, name, display_type, enabled, is_system, remark
FROM sys_dict_type
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetDictionaryItemByID :one
SELECT id, dict_type_id, label, value, color, css_class, sort, enabled,
  is_default, remark
FROM sys_dict_item
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListDictionaryTypesFiltered :many
SELECT d.id, d.code, d.name, d.display_type, d.enabled, d.is_system,
  d.remark,
  (SELECT COUNT(*) FROM sys_dict_item i WHERE i.dict_type_id = d.id AND i.deleted_at IS NULL) AS item_count,
  d.created_at
FROM sys_dict_type d
WHERE d.deleted_at IS NULL
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (d.name LIKE sqlc.narg('keyword_pattern') OR d.code LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('enabled')::boolean IS NULL OR d.enabled = sqlc.narg('enabled'))
ORDER BY d.id DESC;
