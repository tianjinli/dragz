-- name: RoleBypassesRLSSelectPgRoles
SELECT rolname, (rolsuper OR rolbypassrls)
FROM pg_roles
WHERE rolname = current_user

-- name: setTenantSessionSelect
SELECT set_config('app.tenant_id', $1, true)

-- name: setTenantSessionSelect2
SELECT set_config('app.rls_bypass', $1, true)

