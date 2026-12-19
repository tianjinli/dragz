-- name: CreateRole :one
INSERT INTO sys_role (code, name, data_scope, sort, enabled, remark, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
RETURNING id;

-- name: UpdateRole :execrows
UPDATE sys_role SET code = $1, name = $2, data_scope = $3,
  sort = $4, enabled = $5, remark = $6, updated_by = $7
WHERE id = $8 AND deleted_at IS NULL AND is_system = FALSE;

-- name: UpdateRoleStatus :execrows
UPDATE sys_role SET enabled = $1, updated_by = $3
WHERE id = $2 AND deleted_at IS NULL AND is_system = FALSE;

-- name: GetRoleDeleteChecks :one
SELECT r.is_system,
  (SELECT COUNT(*) FROM sys_user_role ur INNER JOIN sys_user u ON u.id = ur.user_id
   WHERE ur.role_id = r.id AND u.deleted_at IS NULL) AS user_count
FROM sys_role r
WHERE r.id = $1 AND r.deleted_at IS NULL;

-- name: SoftDeleteRole :execrows
UPDATE sys_role SET deleted_at = NOW(), enabled = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetRoleDataScope :one
SELECT data_scope FROM sys_role WHERE id = $1 AND deleted_at IS NULL;

-- name: GetRoleStatus :one
SELECT enabled FROM sys_role WHERE id = $1 AND deleted_at IS NULL;

-- name: GetRoleIsSystem :one
SELECT is_system FROM sys_role WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateRoleDataScope :exec
UPDATE sys_role SET data_scope = $1, updated_by = $3 WHERE id = $2;

-- name: ListRoleMenuIDs :many
SELECT menu_id FROM sys_role_menu WHERE role_id = $1 ORDER BY menu_id;

-- name: ListRoleDepartmentIDs :many
SELECT department_id FROM sys_role_department WHERE role_id = $1 ORDER BY department_id;

-- name: DeleteRoleMenus :exec
DELETE FROM sys_role_menu WHERE role_id = $1;

-- name: DeleteRoleDepartments :exec
DELETE FROM sys_role_department WHERE role_id = $1;

-- name: InsertRoleMenu :exec
INSERT INTO sys_role_menu (role_id, menu_id) VALUES ($1, $2);

-- name: InsertRoleDepartment :exec
INSERT INTO sys_role_department (role_id, department_id) VALUES ($1, $2);

-- name: ListRolesFiltered :many
SELECT r.id, r.code, r.name, r.data_scope, r.sort,
  r.enabled, r.is_system, r.remark,
  (SELECT COUNT(*) FROM sys_user_role ur INNER JOIN sys_user u ON u.id = ur.user_id
   WHERE ur.role_id = r.id AND u.deleted_at IS NULL) AS user_count,
  r.created_at
FROM sys_role r
WHERE r.deleted_at IS NULL
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (r.name LIKE sqlc.narg('keyword_pattern') OR r.code LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('enabled')::boolean IS NULL OR r.enabled = sqlc.narg('enabled'))
ORDER BY r.sort, r.id;

-- name: ListMenuResources :many
SELECT id, parent_id, type, name, code,
  route_path, component, redirect, icon, method, path, managed, sort, enabled, created_at, visible
FROM sys_menu
WHERE deleted_at IS NULL
ORDER BY sort, id;

-- name: ListAssignableMenuResources :many
-- Menus an operator may bind to a role or plan. Disabled rows and every menu
-- owned by a disabled plugin are excluded; a missing sys_plugin row counts as
-- disabled. Sidebar visibility is irrelevant here: hidden pages still guard
-- endpoints, so they remain grantable.
SELECT m.id, m.parent_id, m.type, m.name, m.code,
  m.route_path, m.component, m.redirect, m.icon, m.method, m.path, m.managed, m.sort, m.enabled, m.created_at, m.visible
FROM sys_menu m
LEFT JOIN sys_plugin p ON p.plugin_id = m.plugin_id
WHERE m.deleted_at IS NULL
  AND m.enabled = TRUE
  AND (m.plugin_id = '' OR COALESCE(p.enabled, FALSE))
ORDER BY m.sort, m.id;

-- name: CreateMenu :one
-- managed is hardcoded: anything the admin UI creates is a normal row. Only the
-- startup sync sets managed = TRUE, and only for codes the route table declares.
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon,
   method, path, managed, sort, enabled, created_by, updated_by, visible)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, FALSE, $11, $12, $13, $13, $14)
RETURNING id;

-- name: MenuParentIsDescendant :one
SELECT menu_parent_is_descendant(sqlc.arg(menu_id), sqlc.arg(parent_id));

-- name: UpdateMenu :execrows
UPDATE sys_menu SET parent_id = $1, type = $2, name = $3,
  code = $4, route_path = $5, component = $6, redirect = $7, icon = $8,
  method = $9, path = $10,
  sort = $11, enabled = $12,
  updated_by = $13, visible = $15
WHERE id = $14 AND deleted_at IS NULL;

-- name: UpdateMenuStatus :execrows
UPDATE sys_menu SET enabled = $1, updated_by = $3
WHERE id = $2 AND deleted_at IS NULL;

-- name: UpdateMenuVisible :execrows
UPDATE sys_menu SET visible = $1, updated_by = $3
WHERE id = $2 AND deleted_at IS NULL;

-- name: CountMenuChildren :one
SELECT COUNT(*) FROM sys_menu WHERE parent_id = $1 AND deleted_at IS NULL;

-- name: SoftDeleteMenu :execrows
UPDATE sys_menu SET deleted_at = NOW(), enabled = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: DeleteRoleMenusByMenu :exec
DELETE FROM sys_role_menu WHERE menu_id = $1;

-- name: ListCasbinPolicies :many
-- Casbin policies are the granted button nodes, mirroring
-- ListUserPermissionCodes so the enforcer and /auth/codes can never disagree.
-- Like that query this one ignores sys_menu.enabled: status only hides a menu
-- from the sidebar, and revocation is expressed by deleting the grant.
SELECT rm.role_id, r.tenant_id, m.code
FROM sys_role_menu rm
INNER JOIN sys_menu m ON m.id = rm.menu_id
INNER JOIN sys_role r ON r.id = rm.role_id
LEFT JOIN sys_plugin p ON p.plugin_id = m.plugin_id
WHERE m.type = 'button'
  AND m.deleted_at IS NULL
  AND r.enabled = TRUE
  AND r.deleted_at IS NULL
  AND (m.plugin_id = '' OR COALESCE(p.enabled, FALSE))
ORDER BY rm.role_id, m.code;
