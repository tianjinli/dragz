-- 089: file quota bookkeeping flag (2026-12-07).
--
-- FILE-QUOTA-001: uploads only consume the storage_bytes quota when the
-- tenant has a quota row at upload time, but the delete path released bytes
-- unconditionally. Files uploaded while unmetered could hand a tenant quota
-- headroom it never paid for once the plan later meters storage.
-- `quota_consumed` records whether THIS file's bytes were charged, and the
-- delete handler releases only when it is true.
--
-- Additive column; existing databases also receive it via bootstrapStatements.
-- Default FALSE is the conservative reading: historic rows keep today's
-- release behavior is NOT preserved — unmetered-era files will no longer
-- release quota on delete, which is the intended correction.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_file
  ADD COLUMN IF NOT EXISTS quota_consumed BOOLEAN NOT NULL DEFAULT FALSE;

COMMIT;
