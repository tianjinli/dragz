-- name: syncPluginMenusUpdateSysMenu
UPDATE sys_menu SET parent_id = $2, updated_at = NOW()
			 WHERE id = $1 AND deleted_at IS NULL

-- name: retireUndeclaredSelectSysMenu
SELECT id, code FROM sys_menu
			 WHERE type <> 'button' AND plugin_id = $1 AND deleted_at IS NULL

-- name: retireUndeclaredUpdateSysMenu
UPDATE sys_menu SET deleted_at = NOW(), enabled = FALSE, updated_at = NOW()
				 WHERE id = $1 AND deleted_at IS NULL

-- name: listRetiredMenusSelectSysMenu
SELECT id, code FROM sys_menu
			 WHERE type <> 'button' AND plugin_id = $1 AND deleted_at IS NOT NULL
			 ORDER BY id

-- name: listMenuOwnersSelectSysMenu
SELECT id, code, plugin_id FROM sys_menu
		 WHERE type <> 'button' AND deleted_at IS NULL

-- name: revivePluginMenuUpdateSysMenu
UPDATE sys_menu
		 SET deleted_at = NULL, enabled = TRUE, parent_id = 0, type = $2,
		     route_path = $3, component = $4, redirect = $5,
		     icon = $6, updated_at = NOW()
		 WHERE id = $1

-- name: insertPluginMenuInsertSysMenu
INSERT INTO sys_menu
		   (parent_id, type, name, code, route_path, component,
		    redirect, icon, sort, enabled, plugin_id)
		 VALUES (0, $1, $2, $3, $4, $5, $6, $7, $8, TRUE, $9)
		 RETURNING id

-- name: updatePluginMenuUpdateSysMenu
UPDATE sys_menu
		 SET type = $2, route_path = $3, component = $4,
		     redirect = $5, icon = $6, updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL

