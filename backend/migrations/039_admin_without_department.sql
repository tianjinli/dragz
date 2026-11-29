-- The bootstrap administrator is global and does not belong to a department.
-- migrations/001 created it in the root department; clear both the user field
-- and tenant membership so department-scoped views and notifications agree.
BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

UPDATE sys_user
SET department_id = NULL, updated_at = NOW()
WHERE username = 'admin' AND department_id IS NOT NULL;

UPDATE sys_tenant_member
SET department_id = NULL, updated_at = NOW()
WHERE department_id IS NOT NULL
  AND user_id IN (SELECT id FROM sys_user WHERE username = 'admin');

INSERT INTO sys_config (tenant_id, config_group, config_key, name, config_value, is_readonly)
VALUES (0, 'internal', 'migration.039.admin_without_department', 'Admin department migration', 'done', TRUE)
ON CONFLICT (tenant_id, config_key) DO NOTHING;

COMMIT;
