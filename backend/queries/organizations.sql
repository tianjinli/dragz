-- name: CreateDepartment :one
INSERT INTO sys_department
  (parent_id, ancestors, code, name, remark, leader_user_id, sort, enabled, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
RETURNING id;

-- name: GetDepartmentParentInfo :one
SELECT parent_id, ancestors FROM sys_department
WHERE id = $1 AND deleted_at IS NULL;

-- name: UpdateDepartment :execrows
UPDATE sys_department SET parent_id = $1, ancestors = $2, code = $3,
  name = $4, remark = $5, leader_user_id = $6, sort = $7,
  enabled = $8, updated_by = $9
WHERE id = $10 AND deleted_at IS NULL;

-- name: UpdateDepartmentStatus :execrows
UPDATE sys_department SET enabled = $1, updated_by = $3
WHERE id = $2 AND deleted_at IS NULL;

-- name: RewriteDepartmentAncestorsPrefix :exec
-- Subtree maintenance for a move: the mover is the editor of every row whose
-- path changed.
UPDATE sys_department
SET ancestors = CONCAT($1::text, SUBSTRING(ancestors, LENGTH($2::text) + 1)),
    updated_by = $5
WHERE deleted_at IS NULL AND (ancestors = $3 OR ancestors LIKE CONCAT($4::text, ',%'));

-- name: DisableDepartmentDescendants :exec
UPDATE sys_department SET enabled = FALSE, updated_by = $3
WHERE deleted_at IS NULL AND (ancestors = $1 OR ancestors LIKE CONCAT($2::text, ',%'));

-- name: CountDepartmentChildrenAndUsers :one
SELECT
  (SELECT COUNT(*) FROM sys_department WHERE parent_id = $1 AND deleted_at IS NULL) AS child_count,
  (SELECT COUNT(*) FROM sys_tenant_member m
   WHERE m.department_id = $2 AND m.enabled = TRUE) AS user_count;

-- name: SoftDeleteDepartment :execrows
UPDATE sys_department SET deleted_at = NOW(), enabled = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetDepartmentAncestorsStatus :one
SELECT ancestors, enabled FROM sys_department
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListDepartmentNames :many
SELECT id, name FROM sys_department WHERE deleted_at IS NULL;

-- name: ListDepartmentsFiltered :many
SELECT d.id, d.parent_id, d.ancestors, d.code, d.name, d.remark,
  d.leader_user_id, COALESCE(u.nickname, '') AS leader_name, d.sort, d.enabled, d.created_at
FROM sys_department d
LEFT JOIN sys_user u ON u.id = d.leader_user_id AND u.deleted_at IS NULL
WHERE d.deleted_at IS NULL
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (d.name LIKE sqlc.narg('keyword_pattern') OR d.code LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('enabled')::boolean IS NULL OR d.enabled = sqlc.narg('enabled'))
ORDER BY d.ancestors, d.sort, d.id;

-- name: CreatePosition :one
INSERT INTO sys_position (code, name, sort, enabled, remark, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $6)
RETURNING id;

-- name: UpdatePosition :execrows
UPDATE sys_position SET code = $1, name = $2, sort = $3,
  enabled = $4, remark = $5, updated_by = $6
WHERE id = $7 AND deleted_at IS NULL;

-- name: UpdatePositionStatus :execrows
UPDATE sys_position SET enabled = $1, updated_by = $3
WHERE id = $2 AND deleted_at IS NULL;

-- name: CountPositionUsers :one
SELECT COUNT(*) FROM sys_user_position up
INNER JOIN sys_user u ON u.id = up.user_id
WHERE up.position_id = $1 AND u.deleted_at IS NULL;

-- name: SoftDeletePosition :execrows
UPDATE sys_position SET deleted_at = NOW(), enabled = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: CountPositionsFiltered :one
SELECT COUNT(*) FROM sys_position p
WHERE p.deleted_at IS NULL
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (p.name LIKE sqlc.narg('keyword_pattern') OR p.code LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('enabled')::boolean IS NULL OR p.enabled = sqlc.narg('enabled'));

-- name: ListPositionRefsByIDs :many
-- Batch resolve the positions behind a page of members or invites, including
-- disabled ones: a disabled position is still assigned, and the list has to
-- show it as inactive rather than drop the tag.
SELECT p.id, p.code, p.name, p.enabled FROM sys_position p
WHERE p.id = ANY(sqlc.arg(position_ids)::bigint[]) AND p.deleted_at IS NULL
ORDER BY p.sort, p.id;

-- name: ListPositionsFiltered :many
SELECT p.id, p.code, p.name, p.sort, p.enabled, p.remark,
  (SELECT COUNT(*) FROM sys_user_position up INNER JOIN sys_user u ON u.id = up.user_id
   WHERE up.position_id = p.id AND u.deleted_at IS NULL) AS user_count,
  p.created_at
FROM sys_position p
WHERE p.deleted_at IS NULL
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (p.name LIKE sqlc.narg('keyword_pattern') OR p.code LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('enabled')::boolean IS NULL OR p.enabled = sqlc.narg('enabled'))
ORDER BY p.sort, p.id
LIMIT $1 OFFSET $2;
