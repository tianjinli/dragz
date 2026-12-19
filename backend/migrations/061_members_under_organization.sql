-- 成员管理 belongs to 组织权限, not 平台管理.
--
-- Background: 059 moved the page under 组织权限, then the 2026-11-28 bootstrap
-- seed moved it back to 平台管理 (route_path /platform/members, sort 73). Because
-- the page is scope='optional' and bound by the default plan, tenants saw a
-- half-empty 平台管理 folder whose only visible child was 成员管理 — the tenant
-- and plan pages next to it were cut by the plan bound, but the ancestor
-- directory survived because buildRouteTree walks parents of every grant.
--
-- Fix: the page hangs under 组织权限 again, with a path that matches its IA.
-- The scope stays 'optional' (a plan may still choose whether a tenant gets it),
-- which is what keeps it out of the platform-only set.
BEGIN;

UPDATE sys_menu
SET parent_id = (SELECT id FROM sys_menu WHERE code = 'organization' AND deleted_at IS NULL LIMIT 1),
    route_path = '/organization/members',
    route_name = 'SystemMember',
    sort = 16,
    updated_at = NOW()
WHERE code = 'system_member'
  AND deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM sys_menu WHERE code = 'organization' AND deleted_at IS NULL);

-- 组织权限 lands on 用户管理; its old redirect pointed at the members page while
-- the page briefly lived there.
UPDATE sys_menu
SET redirect = '/organization/users', updated_at = NOW()
WHERE code = 'organization'
  AND deleted_at IS NULL
  AND redirect = '/organization/members';

COMMIT;
