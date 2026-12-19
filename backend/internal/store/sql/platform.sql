-- name: ExistsSelectSysTenant
SELECT EXISTS (
  SELECT 1 FROM sys_tenant WHERE id = $1 AND deleted_at IS NULL
)

-- name: ExistsSelectSysTenant2
SELECT t.id, t.code, t.name, t.enabled, t.remark, t.created_at, t.purge_after, t.purge_status, t.slug,
       COALESCE(sub.plan_id, 0), COALESCE(p.name, ''), COALESCE(sub.status, ''),
       COALESCE(sub.ended_at, sub.trial_ends_at), sub.trial_ends_at,
       COALESCE(q.used_value, 0), COALESCE(q.limit_value, 0)
FROM sys_tenant t
LEFT JOIN LATERAL (
  SELECT plan_id, status, trial_ends_at, ended_at
  FROM sys_tenant_subscription
  WHERE tenant_id = t.id AND status IN ('trial', 'active', 'overdue')
  ORDER BY id DESC
  LIMIT 1
) sub ON TRUE
LEFT JOIN sys_plan p ON p.id = sub.plan_id
LEFT JOIN sys_tenant_quota q ON q.tenant_id = t.id AND q.quota_key = 'seats'

-- name: ListPlatformTenantsSelectSysTenant
SELECT COUNT(*) FROM sys_tenant
WHERE deleted_at IS NULL
  AND ($1 = '' OR code ILIKE $2 OR name ILIKE $2)
  AND (NOT $3::boolean OR enabled = $4)

-- name: fillTenantDomainsSelectSysTenantDomain
SELECT tenant_id, host FROM sys_tenant_domain
WHERE tenant_id = ANY($1::bigint[])
ORDER BY tenant_id, id

-- name: CreatePlatformTenantInsertSysTenant
INSERT INTO sys_tenant (code, name, enabled, slug, remark, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $6)
RETURNING id

-- name: UpdatePlatformTenantUpdateSysTenant
UPDATE sys_tenant
SET name = $2,
    remark = $3,
    slug = $4,
    enabled = $5::boolean,
    purge_status = CASE
      WHEN $5::boolean = TRUE AND purge_status = 'pending_delete'
           AND purge_after IS NOT NULL AND purge_after > NOW()
        THEN ''
      ELSE purge_status
    END,
    purge_after = CASE
      WHEN $5::boolean = TRUE AND purge_status = 'pending_delete'
           AND purge_after IS NOT NULL AND purge_after > NOW()
        THEN NULL
      ELSE purge_after
    END,
    updated_at = NOW(),
    updated_by = $6
WHERE id = $1 AND deleted_at IS NULL

-- name: UpdatePlatformTenantStatusSelectSysTenant
SELECT purge_status = 'pending_delete'
FROM sys_tenant
WHERE id = $1 AND deleted_at IS NULL

-- name: UpdatePlatformTenantStatusUpdateSysTenant
UPDATE sys_tenant
SET enabled = $2::boolean,
    purge_status = CASE
      WHEN $2::boolean = TRUE AND purge_status = 'pending_delete' THEN ''
      ELSE purge_status
    END,
    purge_after = CASE
      WHEN $2::boolean = TRUE AND purge_status = 'pending_delete' THEN NULL
      ELSE purge_after
    END,
    updated_at = NOW(),
    updated_by = $3
WHERE id = $1 AND deleted_at IS NULL

-- name: ListPlatformPlansSelectSysPlan
SELECT p.id, p.code, p.name, p.remark, p.enabled, p.sort, p.version, p.created_at,
       COALESCE(e.entitlement_key, ''), COALESCE(e.entitlement_value, '')
FROM sys_plan p
LEFT JOIN sys_plan_entitlement e ON e.plan_id = p.id
WHERE $1 = '' OR p.code ILIKE $2 OR p.name ILIKE $2
ORDER BY p.sort, p.id, e.entitlement_key

-- name: ListPlatformPlansSelectSysPlanMenu
SELECT plan_id, menu_id FROM sys_plan_menu ORDER BY plan_id, menu_id

-- name: CreatePlatformPlanInsertSysPlan
INSERT INTO sys_plan (code, name, remark, enabled, sort, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $6)
RETURNING id

-- name: UpdatePlatformPlanSelectSysPlanIdentity
SELECT code, name FROM sys_plan WHERE id = $1

-- name: UpdatePlatformPlanUpdateSysPlan
UPDATE sys_plan
SET code = $2,
    name = $3,
    remark = COALESCE($4::varchar, remark),
    enabled = COALESCE($5::boolean, enabled),
    sort = COALESCE($6::int, sort),
    updated_at = NOW(),
    updated_by = $7
WHERE id = $1

-- name: propagatePlanInsertSysTenantQuota
INSERT INTO sys_tenant_quota (tenant_id, quota_key, limit_value, used_value)
SELECT s.tenant_id, substring(e.entitlement_key FROM 7), e.entitlement_value::bigint, 0
FROM sys_tenant_subscription s
INNER JOIN sys_plan_entitlement e ON e.plan_id = s.plan_id
WHERE s.plan_id = $1
  AND s.status IN ('trial', 'active', 'overdue')
  AND e.entitlement_key LIKE 'quota.%'
  AND e.entitlement_value ~ '^[0-9]+$'
  AND substring(e.entitlement_key FROM 7) <> ''
ON CONFLICT (tenant_id, quota_key) DO UPDATE
SET limit_value = EXCLUDED.limit_value, updated_at = NOW()

-- name: propagatePlanDeleteSysTenantQuota
DELETE FROM sys_tenant_quota q
USING sys_tenant_subscription s
WHERE s.plan_id = $1
  AND s.status IN ('trial', 'active', 'overdue')
  AND q.tenant_id = s.tenant_id
  AND q.quota_key <> ALL (
    SELECT substring(e.entitlement_key FROM 7)
    FROM sys_plan_entitlement e
    WHERE e.plan_id = $1
      AND e.entitlement_key LIKE 'quota.%'
      AND e.entitlement_value ~ '^[0-9]+$'
      AND substring(e.entitlement_key FROM 7) <> ''
  )

-- name: propagatePlanDeleteSysRoleMenu
DELETE FROM sys_role_menu rm
USING sys_role r
WHERE r.id = rm.role_id
  AND r.deleted_at IS NULL
  AND r.code <> 'super_admin'
  AND r.tenant_id IN (
    SELECT s.tenant_id FROM sys_tenant_subscription s
    WHERE s.plan_id = $1 AND s.status IN ('trial', 'active', 'overdue')
  )
  AND NOT (rm.menu_id = ANY($2::bigint[]))

-- name: propagatePlanInsertSysRoleMenu
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT r.tenant_id, r.id, a.id
FROM sys_role r
CROSS JOIN unnest($2::bigint[]) AS a(id)
WHERE r.code = 'tenant_admin'
  AND r.deleted_at IS NULL
  AND r.tenant_id IN (
    SELECT s.tenant_id FROM sys_tenant_subscription s
    WHERE s.plan_id = $1 AND s.status IN ('trial', 'active', 'overdue')
  )
ON CONFLICT (role_id, menu_id) DO NOTHING

-- name: bumpPlanVersionUpdateSysPlan
UPDATE sys_plan SET version = version + 1, updated_at = NOW(), updated_by = $2
WHERE id = $1
RETURNING version, code, name

-- name: bumpPlanVersionInsertSysPlanVersion
INSERT INTO sys_plan_version (plan_id, version, snapshot, created_by)
VALUES ($1, $2, $3::jsonb, $4)
ON CONFLICT (plan_id, version) DO NOTHING

-- name: UpdatePlatformPlanStatusUpdateSysPlan
UPDATE sys_plan SET enabled = $2, updated_at = NOW(), updated_by = $3
WHERE id = $1

-- name: replacePlanEntitlementsDeleteSysPlanEntitlement
DELETE FROM sys_plan_entitlement WHERE plan_id = $1 AND entitlement_key LIKE 'quota.%'

-- name: replacePlanEntitlementsInsertSysPlanEntitlement
INSERT INTO sys_plan_entitlement (plan_id, entitlement_key, entitlement_value, created_by, updated_by)
VALUES ($1, $2, $3, $4, $4)
ON CONFLICT (plan_id, entitlement_key) DO UPDATE
SET entitlement_value = EXCLUDED.entitlement_value, updated_at = NOW(),
  updated_by = EXCLUDED.updated_by

-- name: loadPlatformPlanSelectSysPlan
SELECT p.id, p.code, p.name, p.remark, p.enabled, p.sort, p.version, p.created_at,
       COALESCE(e.entitlement_key, ''), COALESCE(e.entitlement_value, '')
FROM sys_plan p
LEFT JOIN sys_plan_entitlement e ON e.plan_id = p.id
WHERE p.id = $1
ORDER BY e.entitlement_key

-- name: loadPlatformPlanSelectSysPlanMenu
SELECT menu_id FROM sys_plan_menu WHERE plan_id = $1 ORDER BY menu_id

-- name: requireEnabledPlanSelectSysPlan
SELECT enabled FROM sys_plan WHERE id = $1

-- name: replaceOpenSubscriptionInsertSysTenantSubscription
INSERT INTO sys_tenant_subscription (
  tenant_id, plan_id, status, ended_at, plan_version_id, plan_snapshot, created_by, updated_by
) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $7)
RETURNING id

-- name: replaceOpenSubscriptionUpdateSysTenantSubscription
UPDATE sys_tenant_subscription
SET plan_id = $2, status = $3, ended_at = $4, trial_ends_at = NULL, grace_ends_at = NULL,
    plan_version_id = $5, plan_snapshot = $6::jsonb, updated_at = NOW(), updated_by = $7
WHERE id = $1

-- name: InsertImpersonationSelectSysTenant
SELECT EXISTS (SELECT 1 FROM sys_tenant WHERE id = $1 AND deleted_at IS NULL)

-- name: InsertImpersonationInsertSysTenantImpersonation
INSERT INTO sys_tenant_impersonation
  (tenant_id, actor_user_id, target_user_id, reason, expires_at, created_by)
VALUES ($1, $2, $2, $3, $4, $2)
RETURNING id

-- name: ListPlanVersionsSelectSysPlanExists
SELECT 1 FROM sys_plan WHERE id = $1

-- name: ListPlanVersionsSelectSysPlanVersion
SELECT v.id, v.version, v.snapshot, v.created_at,
       COALESCE(NULLIF(u.nickname, ''), u.username, '')
FROM sys_plan_version v
LEFT JOIN sys_user u ON u.id = v.created_by
WHERE v.plan_id = $1
ORDER BY v.version DESC

