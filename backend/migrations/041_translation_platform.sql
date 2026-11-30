-- 041: translation-platform upgrades (2026-11-29).
--
-- 1) sys_translation.source_hash: the md5 of the source text at the moment the
--    translation was saved. When the owning table's text changes afterwards,
--    the translation page marks the row stale ("needs review") instead of
--    silently showing an outdated wording. Existing rows are backfilled from
--    v_preset_entity so they start with a correct hash.
-- 2) entity_key widens 191 -> 255: keys are built from business codes and a
--    long dictionary value could overflow the old limit.
-- 3) sys_translate_cache: persistent machine-translation cache. A result is a
--    pure function of (source_lang, target_lang, source_text), so it is shared
--    across tenants and processes; the in-process cache of the translate
--    client keeps working, this table survives restarts and spans replicas.
--    No tenant_id and no RLS by design.
--
-- All statements are idempotent and safe to re-run.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_translation
  ALTER COLUMN entity_key TYPE VARCHAR(255);

ALTER TABLE sys_translation
  ADD COLUMN IF NOT EXISTS source_hash VARCHAR(32) NOT NULL DEFAULT '';

-- Backfill only rows that never had a hash; re-running changes nothing.
UPDATE sys_translation t
SET source_hash = md5(e.source)
FROM v_preset_entity e
WHERE e.entity_key = t.entity_key
  AND t.source_hash = '';

CREATE TABLE IF NOT EXISTS sys_translate_cache (
  cache_key VARCHAR(32) PRIMARY KEY,
  source_lang VARCHAR(16) NOT NULL,
  target_lang VARCHAR(16) NOT NULL,
  source_text TEXT NOT NULL,
  result_text TEXT NOT NULL,
  provider VARCHAR(32) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  expires_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_translate_cache_expires
  ON sys_translate_cache (expires_at);

COMMIT;
