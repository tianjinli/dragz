-- Permission buttons: one sys_menu row per declared permission code.
--
-- These statements belong to the startup sync (see store.SyncPermissionMenus),
-- never to the admin UI: method/path/parent_id/plugin_id are owned by the route
-- table, and only name, sort and status may be edited by an administrator.

-- name: ListMenuCodeIDs :many
-- Buttons are excluded: a button may never become the parent of another node.
SELECT code, id FROM sys_menu
WHERE deleted_at IS NULL AND type <> 'button';

-- name: ListButtonMenuCodes :many
-- Only rows the sync owns. A button an administrator created by hand
-- (managed = FALSE) must never be retired just because no route declares it.
SELECT code FROM sys_menu
WHERE type = 'button' AND deleted_at IS NULL AND managed = TRUE;

-- name: ListButtonRouteLabels :many
-- Route labels for audit rows. A button row carries the guarded method/path
-- pattern; the caller shows the stored name as the row's source label.
SELECT code, name, method, path FROM sys_menu
WHERE type = 'button' AND deleted_at IS NULL AND method <> '' AND path <> ''
ORDER BY id;

-- name: RevivePermissionButton :one
-- Brings an existing button row back in line with the route table, whether it
-- is live or was retired by SoftDeleteStaleButton. Reviving in place is what
-- keeps the grants: sys_role_menu points at this id, so a fresh INSERT would
-- leave them attached to a tombstone nobody can see any more.
-- name and sort are deliberately NOT touched: an administrator's rename and
-- ordering survive every restart. status is preserved for a live row for the
-- same reason — an administrator's on/off choice is a display preference, not
-- something the route table owns — while a tombstone comes back enabled,
-- because a revived button starts a new life. managed is forced to 1: a
-- hand-made button whose code later appears in the route table is adopted by
-- the sync, because the route table owns the code.
-- A page or directory holding the code is never taken over: type = 'button'
-- makes this match no row, and the caller falls back to an INSERT, which the
-- partial unique index rejects with a duplicate the caller reports as
-- ErrMenuCodeTaken.
-- One row only: uk_menu_code is unique among live rows, so an administrator
-- who deleted a button and recreated the code leaves tombstones behind. The
-- live row wins; otherwise the newest tombstone is revived, which is the one
-- whose grants are worth inheriting.
UPDATE sys_menu
SET parent_id = $1,
    method = $2,
    path = $3,
    plugin_id = $4,
    managed = TRUE,
    enabled = CASE WHEN sys_menu.deleted_at IS NULL THEN sys_menu.enabled ELSE TRUE END,
    deleted_at = NULL,
    updated_at = NOW()
WHERE id = (
  SELECT m.id FROM sys_menu m
  WHERE m.code = $5 AND m.type = 'button'
  ORDER BY (m.deleted_at IS NULL) DESC, m.id DESC
  LIMIT 1
)
RETURNING id;

-- name: InsertPermissionButton :exec
-- First sight of a code: no button row exists at all, not even a retired one.
INSERT INTO sys_menu
  (parent_id, type, name, code, method, path, sort, enabled, plugin_id, managed)
VALUES ($1, 'button', $2, $3, $4, $5, $6, TRUE, $7, TRUE);

-- name: SoftDeleteStaleButton :exec
-- Grants are intentionally left in place so a re-added route inherits them.
UPDATE sys_menu
SET deleted_at = NOW(), enabled = FALSE, updated_at = NOW()
WHERE code = $1 AND type = 'button' AND deleted_at IS NULL AND managed = TRUE;

-- name: GrantAllButtonsToSystemRole :exec
-- Role 1 is the built-in super administrator: its grants are not editable and
-- its users bypass Casbin, so re-granting on every boot cannot surprise anyone.
INSERT INTO sys_role_menu (role_id, menu_id)
SELECT 1, id FROM sys_menu WHERE type = 'button' AND deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- name: CopyPermissionButtonRoleGrants :exec
-- A permission code split out of a shared code inherits the shared button's
-- role grants the first time it is created, so existing roles keep the access
-- the shared code used to imply. Called only on INSERT, never on revive, so a
-- later intentional revocation is not re-granted on the next boot.
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT rm.tenant_id, rm.role_id, target.id
FROM sys_role_menu rm
JOIN sys_menu src ON src.id = rm.menu_id
  AND src.type = 'button' AND src.code = sqlc.arg(src_code) AND src.deleted_at IS NULL
JOIN sys_menu target ON target.type = 'button'
  AND target.code = sqlc.arg(dst_code) AND target.deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- name: CopyPermissionButtonPlanGrants :exec
-- Plan bindings follow the same rule as role grants: a plan that bound the
-- shared button must keep the split-out actions inside its menu bound.
INSERT INTO sys_plan_menu (plan_id, menu_id, created_by)
SELECT pm.plan_id, target.id, pm.created_by
FROM sys_plan_menu pm
JOIN sys_menu src ON src.id = pm.menu_id
  AND src.type = 'button' AND src.code = sqlc.arg(src_code) AND src.deleted_at IS NULL
JOIN sys_menu target ON target.type = 'button'
  AND target.code = sqlc.arg(dst_code) AND target.deleted_at IS NULL
ON CONFLICT DO NOTHING;

-- name: GetMenuType :one
SELECT type FROM sys_menu WHERE id = $1 AND deleted_at IS NULL;

-- name: GetMenuManagedFields :one
-- Everything the sync owns, locked for the duration of the update transaction
-- so a concurrent sync cannot interleave with an administrator's edit.
SELECT parent_id, type, code, method, path, plugin_id, enabled, managed
FROM sys_menu
WHERE id = $1 AND deleted_at IS NULL
FOR UPDATE;
