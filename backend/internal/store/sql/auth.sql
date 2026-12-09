-- name: MenusSelectSysMenu
SELECT id, parent_id, type, name, code, route_path, component, redirect, icon, sort
FROM sys_menu
WHERE code = 'dashboard'
  AND deleted_at IS NULL
  AND enabled = TRUE
  AND visible = TRUE
  AND type <> 'button'
LIMIT 1

