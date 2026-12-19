-- 090: sys_config_log tenant RLS (2026-12-07).
--
-- AUDIT-TENANT-011: the table carried tenant_id (added for the platform/tenant
-- config split) but never got a row security policy and was absent from the
-- purge list. Any future read page would have been cross-tenant visible, and
-- purged tenants left their config-change history behind.
--
-- tenant_id 0 rows are platform-scope changes: they stay reachable only
-- through the bypass identity, same convention as the login/mail logs.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

CREATE INDEX IF NOT EXISTS idx_config_log_tenant_created
  ON sys_config_log (tenant_id, created_at DESC, id DESC);

ALTER TABLE sys_config_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE sys_config_log FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON sys_config_log;
CREATE POLICY tenant_isolation ON sys_config_log
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());

COMMIT;
