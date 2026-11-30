-- 045: remember translation codes deleted from the management page (2026-11-30).
--
-- A translation row is not the preset entity itself: deleting every language
-- of a code must not remove the menu/dictionary row that owns the Chinese
-- source. But the operator still expects the deleted code to disappear from
-- the translation page. This table is the tombstone that makes it vanish from
-- the list and the completion counts while leaving the source catalog intact.
--
-- Adding a translation again clears the marker, so the code returns to the
-- list exactly once: on the next explicit save, not on a page reload.
-- Translations are global, so this table has no tenant_id and no RLS.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

CREATE TABLE IF NOT EXISTS sys_translation_hidden_code (
  code VARCHAR(255) PRIMARY KEY,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

COMMIT;
