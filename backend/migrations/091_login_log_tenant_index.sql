-- 091: login log tenant+time index (2026-12-07).
--
-- R2-PERF-001: sys_login_log has tenant RLS (090-era policy) and the console
-- page reads it as `WHERE <filters> ORDER BY created_at DESC LIMIT 20 OFFSET n`
-- inside the tenant session. The only indexes were (user_id, created_at),
-- (username, created_at) and (success, created_at), so the default page — no
-- filters, newest first — had to scan the whole table and sort before the RLS
-- predicate could cut it down. sys_operation_log already carries the matching
-- (tenant_id, created_at DESC) index; this closes the same gap for logins.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

CREATE INDEX IF NOT EXISTS idx_login_log_tenant_created
  ON sys_login_log (tenant_id, created_at DESC, id DESC);

COMMIT;
