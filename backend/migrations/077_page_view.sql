-- Page-view beacon for workbench PV/UV charts. Authenticated SPA navigations
-- write one row per first enter of a route; KeepAlive tab switches are filtered
-- on the client. tenant_id is always supplied by the writer (no fill trigger).
BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

CREATE TABLE IF NOT EXISTS sys_page_view (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL DEFAULT 0,
  user_id BIGINT NOT NULL,
  path VARCHAR(500) NOT NULL DEFAULT '',
  ip VARCHAR(64) NOT NULL DEFAULT '',
  user_agent VARCHAR(1000) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_page_view_tenant_created
  ON sys_page_view (tenant_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_page_view_tenant_created_user
  ON sys_page_view (tenant_id, created_at, user_id);

ALTER TABLE sys_page_view ENABLE ROW LEVEL SECURITY;
ALTER TABLE sys_page_view FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON sys_page_view;
CREATE POLICY tenant_isolation ON sys_page_view
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());

COMMIT;
