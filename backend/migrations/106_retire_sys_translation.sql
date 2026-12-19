-- 106: retire the preset-data translation layer (2026-12-18).
--
-- sys_translation carried editable translations for preset data (menus,
-- permission buttons, dictionaries, operation-log labels, and the role/dept/
-- post/job/storage seed names). The new design splits those by their source of
-- truth and removes the table entirely:
--
--   - menu / perm / dict labels are code-defined assets: the English labels
--     move to the frontend language packs (frontend locales, "menu" / "perm" /
--     "dict" namespaces); the DB name columns stay as the Chinese source and
--     the display fallback (t('menu.' + code) ?? name).
--   - operation.module.* / operation.action.* labels were always code-defined
--     (internal/auditlog moduleCatalog / actionCatalog); the table only held
--     admin-edited overrides.
--   - role / dept / post / job / storage / plugin entities keep their source
--     language inline in their own columns.
--
-- The one-off export tool (backend/cmd/translation-export) dumps everything
-- this migration deletes into JSON drafts; run it before deploying if any
-- administrator-edited labels need to be preserved.
--
-- The translation management page and /api/system/translations* routes are
-- removed in the same release, so this file must ship with that binary: the
-- runner applies migrations at startup, before the router is built.
--
-- Fresh installs run 001 (create) then 106 (drop) and converge on the same
-- final shape. Idempotent: every statement is guarded.

BEGIN;

-- ---- 1. Remove the translation management page, its buttons and grants ----
-- The page row (001 seeds id 24, code system_translation) and the button rows
-- the startup permission sync created under it (system:translation:*).

DELETE FROM sys_role_menu
 WHERE menu_id IN (SELECT id FROM sys_menu
                    WHERE code = 'system_translation'
                       OR code LIKE 'system:translation:%');

DELETE FROM sys_plan_menu
 WHERE menu_id IN (SELECT id FROM sys_menu
                    WHERE code = 'system_translation'
                       OR code LIKE 'system:translation:%');

DELETE FROM sys_menu
 WHERE code = 'system_translation'
    OR code LIKE 'system:translation:%';

-- ---- 2. Drop the catalog views ----
-- v_preset_entity unions menu/perm/dict rows plus operation.* rows from
-- sys_translation itself (105); v_preset_source_row is the write-side twin.
-- Both are only read by the translation page and its sync, which this release
-- deletes.

DROP VIEW IF EXISTS v_preset_entity;
DROP VIEW IF EXISTS v_preset_source_row;

-- ---- 3. Drop the tables ----
-- sys_translation_hidden_code (045) only existed to hide deleted entries on
-- the translation page; with the page gone it has no reader.

DROP TABLE IF EXISTS sys_translation_hidden_code;
DROP TABLE IF EXISTS sys_translation;

COMMIT;
