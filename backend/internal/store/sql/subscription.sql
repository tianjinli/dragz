-- name: ReplaceTenantSubscriptionInsertSysTenantSubscription
INSERT INTO sys_tenant_subscription (
  tenant_id, plan_id, status, grace_ends_at, ended_at,
  plan_version_id, plan_snapshot, created_by, updated_by
) VALUES (
  $1, $2, $3,
  CASE WHEN $3 = 'overdue' THEN NOW() + INTERVAL '7 days' ELSE NULL END,
  CASE WHEN $3 = 'cancelled' THEN NOW() ELSE NULL END,
  $4, $5::jsonb, $6, $6
)
RETURNING id

-- name: syncTenantGateFromSubscriptionUpdateSysTenant
UPDATE sys_tenant SET enabled = $2, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL

-- name: requireTenantAndPlanSelectSysTenant
SELECT EXISTS (SELECT 1 FROM sys_tenant WHERE id = $1 AND deleted_at IS NULL)

-- name: requireTenantAndPlanSelectSysPlan
SELECT EXISTS (SELECT 1 FROM sys_plan WHERE id = $1)

-- name: loadOpenSubscriptionSelectSysTenantSubscription
SELECT id, plan_id, status
FROM sys_tenant_subscription
WHERE tenant_id = $1 AND status IN ('trial', 'active', 'overdue')
ORDER BY id DESC
LIMIT 1

-- name: retireOtherActiveUpdateSysTenantSubscription
UPDATE sys_tenant_subscription
SET status = 'cancelled', ended_at = COALESCE(ended_at, NOW()), updated_at = NOW(), updated_by = $3
WHERE tenant_id = $1 AND status = 'active' AND id <> $2

-- name: updateSubscriptionRowWithPlanUpdateSysTenantSubscription
UPDATE sys_tenant_subscription
SET plan_version_id = $2, plan_snapshot = $3::jsonb
WHERE id = $1

-- name: updateSubscriptionRowUpdateSysTenantSubscription
UPDATE sys_tenant_subscription
SET plan_id = $2,
    status = $3,
    grace_ends_at = CASE
      WHEN $3 = 'overdue' THEN COALESCE(grace_ends_at, NOW() + INTERVAL '7 days')
      WHEN $3 IN ('active', 'trial') THEN NULL
      ELSE grace_ends_at
    END,
    ended_at = CASE
      WHEN $3 = 'cancelled' THEN COALESCE(ended_at, NOW())
      WHEN $3 IN ('active', 'trial') THEN NULL
      ELSE ended_at
    END,
    updated_at = NOW(),
    updated_by = $4
WHERE id = $1

-- name: reconcileMoveUpdateSysTenantSubscription
UPDATE sys_tenant_subscription
SET status = $2,
    grace_ends_at = CASE
      WHEN $2 = 'overdue' THEN COALESCE(grace_ends_at, NOW() + INTERVAL '7 days')
      ELSE grace_ends_at
    END,
    ended_at = CASE
      WHEN $2 = 'cancelled' THEN COALESCE(ended_at, NOW())
      ELSE ended_at
    END,
    updated_at = NOW()
WHERE id = $1 AND status = $3

-- name: reconcileMoveUpdateSysTenant
UPDATE sys_tenant SET enabled = FALSE, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL


-- name: ReconcileMoveSelectSysTenantSubscription
SELECT id, tenant_id
FROM sys_tenant_subscription
WHERE %s
ORDER BY id
FOR UPDATE
