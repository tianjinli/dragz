-- 056: sys_login_log carries tenant_id (2026-12-02).
--
-- A login attempt is tenant data. Until now the table was global, so anyone
-- holding `system:login-log:query` in any tenant read every tenant's attempts,
-- and the dashboard counters mixed all tenants together.
--
-- tenant_id 0 means "unattributed": the username did not resolve to an account
-- this deployment can name, so no tenant owns the row. Those rows stay visible
-- to the platform identity only (app.rls_bypass), never to a tenant admin.
--
-- No app_fill_tenant_id trigger on purpose. A login runs before any tenant
-- session exists, so an explicit 0 has to stay 0 instead of tripping the
-- "app.tenant_id is not set; refusing to guess" guard. The insert sites pass
-- the column themselves and open their transaction on the tenant they
-- resolved, which turns the WITH CHECK below into a real assertion: a row may
-- only land in the tenant the session is scoped to.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_login_log ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL DEFAULT 0;

-- Backfill only what can be attributed without guessing: an account with
-- exactly one active membership belongs to that tenant. An account in several
-- tenants, or a username with no account, stays 0.
UPDATE sys_login_log l
SET tenant_id = m.tenant_id
FROM (
  SELECT user_id, MIN(tenant_id) AS tenant_id
  FROM sys_tenant_member
  WHERE status = 1
  GROUP BY user_id
  HAVING COUNT(*) = 1
) m
WHERE l.tenant_id = 0
  AND l.user_id IS NOT NULL
  AND l.user_id = m.user_id;

-- Rows written for unknown usernames carry no user_id; match them by the
-- username that the list query already uses to join the display name.
UPDATE sys_login_log l
SET tenant_id = m.tenant_id
FROM sys_user u
JOIN (
  SELECT user_id, MIN(tenant_id) AS tenant_id
  FROM sys_tenant_member
  WHERE status = 1
  GROUP BY user_id
  HAVING COUNT(*) = 1
) m ON m.user_id = u.id
WHERE l.tenant_id = 0
  AND l.user_id IS NULL
  AND u.deleted_at IS NULL
  AND u.username = l.username;

-- The list page orders by created_at DESC and the dashboard aggregates by
-- day, both now behind a tenant predicate.
CREATE INDEX IF NOT EXISTS idx_login_log_tenant_created
  ON sys_login_log (tenant_id, created_at DESC, id DESC);

ALTER TABLE sys_login_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE sys_login_log FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON sys_login_log;
CREATE POLICY tenant_isolation ON sys_login_log
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());

COMMIT;
