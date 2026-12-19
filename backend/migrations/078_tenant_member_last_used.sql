-- Remember which tenant a user last entered so platform/shared-host login can
-- reopen that workspace instead of always picking the oldest membership id.
-- Host-bound login still forces the host tenant; this only affects issueTenantID
-- when no host tenant is present. Invalid memberships fall through via the
-- status/deleted filters on FirstTenantForUser.
BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

ALTER TABLE sys_tenant_member
  ADD COLUMN IF NOT EXISTS last_used_at TIMESTAMPTZ NULL;

-- Best-effort backfill from successful login rows. Disabled/removed tenants
-- stay NULL and lose the race to a live membership on the next login.
UPDATE sys_tenant_member m
SET last_used_at = src.last_at
FROM (
  SELECT l.user_id, l.tenant_id, MAX(l.created_at) AS last_at
  FROM sys_login_log l
  WHERE l.success = 1
    AND l.user_id IS NOT NULL
    AND l.tenant_id <> 0
  GROUP BY l.user_id, l.tenant_id
) src
WHERE m.user_id = src.user_id
  AND m.tenant_id = src.tenant_id
  AND m.last_used_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_tenant_member_user_last_used
  ON sys_tenant_member (user_id, last_used_at DESC NULLS LAST);

COMMIT;
