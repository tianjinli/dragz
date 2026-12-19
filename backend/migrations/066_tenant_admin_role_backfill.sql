-- Bind the built-in tenant_admin role for members already flagged as
-- tenant administrators. Menus/permission codes come from role grants, so a
-- flag-only admin previously saw an empty sidebar until someone assigned a role.
BEGIN;

INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
SELECT m.tenant_id, m.user_id, r.id, 0
FROM sys_tenant_member m
INNER JOIN sys_role r
  ON r.tenant_id = m.tenant_id
 AND r.code = 'tenant_admin'
 AND r.deleted_at IS NULL
WHERE m.is_tenant_admin = TRUE
  AND NOT EXISTS (
    SELECT 1
    FROM sys_user_role ur
    WHERE ur.user_id = m.user_id
      AND ur.role_id = r.id
  );

COMMIT;
