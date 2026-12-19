-- 096: path-style access on by default (2026-12-16).
--
-- S3 path-style addressing (/bucket/key) is what MinIO and most S3-compatible
-- gateways expect, while virtual-hosted style (bucket.host/key) only works for
-- providers that expose a per-bucket DNS name. The column was created with
-- DEFAULT FALSE, so a configuration inserted without an explicit value ended
-- up in the less widely supported mode.
--
-- Only the column default changes; existing rows keep the value they were
-- saved with, so already-working virtual-hosted setups are untouched.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_storage_config
  ALTER COLUMN path_style SET DEFAULT TRUE;

COMMIT;
