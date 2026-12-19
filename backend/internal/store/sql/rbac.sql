-- name: AssertPositionsAssignableSelectSysPosition
SELECT enabled FROM sys_position
WHERE id = $1 AND deleted_at IS NULL

-- name: assertMenuParentAssignableSelectSysMenu
SELECT m.enabled AND (m.plugin_id = '' OR COALESCE(p.enabled, FALSE))
FROM sys_menu m
LEFT JOIN sys_plugin p ON p.plugin_id = m.plugin_id
WHERE m.id = $1 AND m.deleted_at IS NULL

-- name: UpdateMenuSelectSysMenu
SELECT parent_id FROM sys_menu
WHERE id = $1 AND deleted_at IS NULL

