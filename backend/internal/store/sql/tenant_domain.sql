-- name: ResolveByHostSelectSysTenantDomain
SELECT t.id, t.slug, t.name
FROM sys_tenant_domain d
INNER JOIN sys_tenant t ON t.id = d.tenant_id
WHERE (d.host = $1 OR d.host LIKE $1 || ':%'
       OR d.host = '[' || $1 || ']' OR d.host LIKE '[' || $1 || ']:%')
  AND d.verified_at IS NOT NULL AND t.deleted_at IS NULL

-- name: ResolveByHostSelectSysTenant
SELECT id, slug, name
FROM sys_tenant
WHERE slug = $1 AND deleted_at IS NULL

-- name: SetSlugUpdateSysTenant
UPDATE sys_tenant SET slug = $2, updated_at = NOW(), updated_by = $3
WHERE id = $1 AND deleted_at IS NULL

-- name: ListDomainsSelectSysTenantDomain
SELECT id, tenant_id, host, verified_at, is_primary, created_at
FROM sys_tenant_domain
WHERE tenant_id = $1
ORDER BY id

-- name: AddDomainInsertSysTenantDomain
INSERT INTO sys_tenant_domain (tenant_id, host, created_by, updated_by)
VALUES ($1, $2, $3, $3)
RETURNING id, tenant_id, host, verified_at, is_primary, created_at

-- name: MarkDomainVerifiedUpdateSysTenantDomain
UPDATE sys_tenant_domain
SET verified_at = NOW(), updated_at = NOW(), updated_by = $3
WHERE id = $1 AND tenant_id = $2

-- name: InviteHostSelectSysTenantDomain
SELECT host
FROM sys_tenant_domain
WHERE tenant_id = $1
ORDER BY is_primary DESC,
         (verified_at IS NOT NULL) DESC,
         id
LIMIT 1

-- name: InviteHostSelectSysTenant
SELECT slug FROM sys_tenant WHERE id = $1 AND deleted_at IS NULL

-- name: RemoveDomainDeleteSysTenantDomain
DELETE FROM sys_tenant_domain WHERE id = $1 AND tenant_id = $2

-- name: tenantExistsSelectSysTenant
SELECT EXISTS (
  SELECT 1 FROM sys_tenant WHERE id = $1 AND deleted_at IS NULL
)

