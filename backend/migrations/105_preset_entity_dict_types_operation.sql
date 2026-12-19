-- 105: make v_preset_entity the single catalog the translation page manages
-- (2026-12-18).
--
-- Two branches were missing or only present in the schema snapshot:
--   * built-in dictionary TYPE names (dict.<type code>). Migration 047 moved
--     them from dicttype.<code> to dict.<code> and both the seeds and
--     localizeDictTypes read/write them, but the view only listed item keys.
--     Without this branch the type labels were invisible on the translation
--     page and purgeOrphans treated them as orphans and deleted them.
--   * operation.* (module/action labels whose Chinese source is the zh row in
--     sys_translation). Migration 046 rebuilt the view for installs that still
--     called the column entity_key and dropped this branch, so migrated and
--     freshly-initialised databases disagreed.
--
-- CREATE OR REPLACE keeps the view's column names/types and existing options
-- (migration 049 reset security_invoker). Idempotent: re-running replaces the
-- view with the same definition.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

CREATE OR REPLACE VIEW v_preset_entity AS
  -- Only the first branch carries the column names: a CREATE VIEW column list
  -- is legal SQL but sqlc cannot read it, so the aliases live on the SELECT.
  -- Translation management is intentionally narrow: menu pages/buttons,
  -- built-in dictionary types and items, and operation labels. Other
  -- namespaces (role/dept/post/job/storage) are maintained from their own
  -- entity pages and are deliberately absent here.
  SELECT 'menu.' || code AS code, name AS source, updated_at FROM sys_menu
    WHERE deleted_at IS NULL AND type IN ('page', 'directory')
  UNION ALL
  SELECT 'perm.' || code, name, updated_at FROM sys_menu
    WHERE deleted_at IS NULL AND type = 'button'
  UNION ALL
  SELECT 'dict.' || code, name, updated_at FROM sys_dict_type
    WHERE deleted_at IS NULL AND is_system = TRUE
  UNION ALL
  SELECT 'dict.' || dt.code || '.' || di.value, di.label, di.updated_at
    FROM sys_dict_item di JOIN sys_dict_type dt ON dt.id = di.dict_type_id
    WHERE di.deleted_at IS NULL AND dt.deleted_at IS NULL AND dt.is_system = TRUE
  UNION ALL
  -- operation.* has no owning table: the Chinese label is the zh row stored in
  -- sys_translation itself, so the translation page can maintain module/action
  -- labels without a new table or a menu_id column.
  SELECT code, value::varchar(128), updated_at FROM sys_translation
    WHERE lang = 'zh' AND code LIKE 'operation.%';

COMMIT;
