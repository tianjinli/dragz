-- 055: Plan menu binding, storage quota seed and subscription integrity.
--
-- A plan now owns three things: a set of menus, a seat limit and a storage
-- limit. The menu set is the tenant's upper bound: the tenant_admin role is
-- granted exactly it, and tenant-created roles cannot be granted anything
-- outside it. Because a plan edit must take effect for existing tenants, the
-- binding lives in a real table that is read on every request rather than in
-- the JSONB snapshot.
--
-- The same statements live in store/plugin.go's bootstrapStatements: the
-- project has no migration runner, so an existing database reaches this shape
-- through that list or not at all.
--
-- Idempotent: every step is guarded. Safe to run again.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

-- ---------------------------------------------------------------------------
-- 1. Plan → menu binding
-- ---------------------------------------------------------------------------
-- Directories and pages only. Buttons are expanded downwards when the bound is
-- resolved, and ancestor directories upwards, so a page added later under an
-- existing directory is still reachable.
CREATE TABLE IF NOT EXISTS sys_plan_menu (
  plan_id BIGINT NOT NULL,
  menu_id BIGINT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (plan_id, menu_id)
);

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_plan_menu_plan') THEN
    ALTER TABLE sys_plan_menu
      ADD CONSTRAINT fk_plan_menu_plan
      FOREIGN KEY (plan_id) REFERENCES sys_plan (id) ON DELETE CASCADE;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_plan_menu_menu') THEN
    ALTER TABLE sys_plan_menu
      ADD CONSTRAINT fk_plan_menu_menu
      FOREIGN KEY (menu_id) REFERENCES sys_menu (id) ON DELETE CASCADE;
  END IF;
END
$$;

CREATE INDEX IF NOT EXISTS idx_plan_menu_menu ON sys_plan_menu (menu_id);

-- The built-in free plan gets back the pages the tenant_admin role had hard
-- coded before this table existed, so no live tenant changes shape on upgrade.
INSERT INTO sys_plan_menu (plan_id, menu_id)
SELECT p.id, m.id
FROM sys_plan p
CROSS JOIN sys_menu m
WHERE p.code = 'free'
  AND m.deleted_at IS NULL
  AND m.code = ANY(ARRAY[
    'dashboard', 'system_member', 'system_department', 'system_position',
    'system_role', 'system_config', 'system_notice', 'system_file',
    'system_online', 'system_login_log', 'system_operation_log'
  ])
ON CONFLICT (plan_id, menu_id) DO NOTHING;

-- ---------------------------------------------------------------------------
-- 2. Storage quota for the free plan
-- ---------------------------------------------------------------------------
-- 10 GiB. The upload handlers already consume `storage_bytes`; the key simply
-- had no catalogue entry, so the check never ran.
INSERT INTO sys_plan_entitlement (plan_id, entitlement_key, entitlement_value)
SELECT p.id, 'quota.storage_bytes', '10737418240'
FROM sys_plan p
WHERE p.code = 'free'
  AND NOT EXISTS (
    SELECT 1 FROM sys_plan_entitlement e
    WHERE e.plan_id = p.id AND e.entitlement_key = 'quota.storage_bytes'
  );

-- ---------------------------------------------------------------------------
-- 3. Materialise quota rows for tenants that never got one
-- ---------------------------------------------------------------------------
-- sys_tenant_quota was empty on databases provisioned before quota rows were
-- written, which silently disabled both the seat and the storage limit.
INSERT INTO sys_tenant_quota (tenant_id, quota_key, limit_value, used_value)
SELECT s.tenant_id,
       substring(e.entitlement_key FROM 7),
       e.entitlement_value::bigint,
       0
FROM sys_tenant_subscription s
INNER JOIN sys_plan_entitlement e ON e.plan_id = s.plan_id
WHERE s.status IN ('trial', 'active', 'overdue')
  AND e.entitlement_key LIKE 'quota.%'
  AND e.entitlement_value ~ '^[0-9]+$'
  AND substring(e.entitlement_key FROM 7) <> ''
ON CONFLICT (tenant_id, quota_key) DO UPDATE
SET limit_value = EXCLUDED.limit_value, updated_at = NOW();

-- Seats: the member count is the source of truth, so align it before the limit
-- can start rejecting creates.
UPDATE sys_tenant_quota q
SET used_value = m.total, updated_at = NOW()
FROM (
  SELECT tenant_id, COUNT(*) AS total
  FROM sys_tenant_member
  WHERE status = 1
  GROUP BY tenant_id
) m
WHERE q.quota_key = 'seats'
  AND q.tenant_id = m.tenant_id
  AND q.used_value <> m.total;

-- Storage: only backfill rows that are still at zero. Uploads increment this
-- counter transactionally, so a non-zero value must not be recomputed.
UPDATE sys_tenant_quota q
SET used_value = f.total, updated_at = NOW()
FROM (
  SELECT tenant_id, COALESCE(SUM(size), 0) AS total
  FROM sys_file
  WHERE deleted_at IS NULL AND status = 'ready'
  GROUP BY tenant_id
) f
WHERE q.quota_key = 'storage_bytes'
  AND q.tenant_id = f.tenant_id
  AND q.used_value = 0
  AND f.total > 0;

-- ---------------------------------------------------------------------------
-- 4. Subscription integrity
-- ---------------------------------------------------------------------------
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_subscription_tenant') THEN
    ALTER TABLE sys_tenant_subscription
      ADD CONSTRAINT fk_subscription_tenant
      FOREIGN KEY (tenant_id) REFERENCES sys_tenant (id);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_subscription_plan') THEN
    ALTER TABLE sys_tenant_subscription
      ADD CONSTRAINT fk_subscription_plan
      FOREIGN KEY (plan_id) REFERENCES sys_plan (id);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_subscription_status') THEN
    ALTER TABLE sys_tenant_subscription
      ADD CONSTRAINT ck_subscription_status
      CHECK (status IN ('trial', 'active', 'overdue', 'cancelled'));
  END IF;
END
$$;

-- One open subscription per tenant, not just one active row: trial and overdue
-- are open states too, and two of them made the lifecycle read pick a row by
-- ORDER BY id DESC. Replaces the narrower index from 013.
DROP INDEX IF EXISTS uk_tenant_subscription_active;
CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_subscription_open
  ON sys_tenant_subscription (tenant_id)
  WHERE status IN ('trial', 'active', 'overdue');

COMMIT;
