-- 定时任务 is a platform operator tool: jobs run with platform-wide scope and
-- their execution log is the same feature. Move both under 平台管理, and drop
-- the tenant plan/role grants so the tenant sidebar does not gain a
-- half-empty 平台管理 directory (the failure 061 fixed for 成员管理).
BEGIN;

UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/jobs',
    sort = 78, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_job' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/jobs' OR m.sort <> 78);

UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/job-logs',
    sort = 79, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_job_log' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/job-logs' OR m.sort <> 79);

-- Button rows carry their own role_menu grants; revoke the whole subtree or
-- tenant roles keep the system:job:manage API after the page is gone.
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code IN ('system_job', 'system_job_log')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM moved);
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code IN ('system_job', 'system_job_log')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM moved)
  AND role_id NOT IN (SELECT id FROM sys_role WHERE code = 'super_admin' AND deleted_at IS NULL);

COMMIT;
