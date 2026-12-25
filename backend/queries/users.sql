-- name: GetUserByID :one
SELECT id, username, password_hash, nickname, email, mobile, enabled,
  is_super_admin, must_change_password, password_usable, failed_login_count, locked_until, token_version, avatar_file_id,
  gender, birthday, bio, created_at, updated_at, last_login_at, password_changed_at
FROM sys_user
WHERE id = $1 AND deleted_at IS NULL
LIMIT 1;

-- name: GetUserByUsername :one
-- Username uniqueness is on lower(username); login must match the same way.
SELECT id, username, password_hash, nickname, email, mobile, enabled,
  is_super_admin, must_change_password, password_usable, failed_login_count, locked_until, token_version
FROM sys_user
WHERE lower(username) = lower(sqlc.arg(username)) AND deleted_at IS NULL
LIMIT 1;

-- name: CountActiveUsers :one
SELECT COUNT(*) FROM sys_user WHERE deleted_at IS NULL;

-- name: CreateBootstrapAdmin :one
INSERT INTO sys_user
  (username, password_hash, nickname, enabled, is_super_admin, must_change_password)
VALUES ($1, $2, 'Administrator', TRUE, TRUE, FALSE)
RETURNING id;

-- name: InsertUserRole :exec
INSERT INTO sys_user_role (user_id, role_id, created_by) VALUES ($1, $2, $3);

-- name: UpdateSelfProfile :execrows
-- Email and mobile move through verified contact endpoints; this only covers
-- the self-service profile fields (nickname / birthday / gender / bio / avatar).
UPDATE sys_user
SET nickname = $1, avatar_file_id = $2,
  gender = COALESCE(sqlc.narg(gender)::smallint, gender),
  birthday = CASE WHEN sqlc.narg(clear_birthday)::boolean THEN NULL ELSE COALESCE(sqlc.narg(birthday)::date, birthday) END,
  bio = COALESCE(sqlc.narg(bio)::text, bio),
  updated_at = NOW(), updated_by = $3
WHERE id = $4 AND deleted_at IS NULL;

-- name: UpdateSelfEmail :execrows
UPDATE sys_user
SET email = $1, updated_at = NOW(), updated_by = $2
WHERE id = $3 AND deleted_at IS NULL;

-- name: UpdateSelfMobile :execrows
UPDATE sys_user
SET mobile = $1, updated_at = NOW(), updated_by = $2
WHERE id = $3 AND deleted_at IS NULL;

-- name: ChangeSelfPassword :execrows
-- The old hash is part of the predicate so two concurrent submissions (or an
-- admin reset landing between the handler's read and this write) cannot both
-- succeed: the loser sees zero affected rows and must re-authenticate.
UPDATE sys_user
SET password_hash = $1, must_change_password = FALSE, password_usable = TRUE, password_changed_at = NOW(),
  failed_login_count = 0, locked_until = NULL, token_version = token_version + 1, updated_at = NOW()
WHERE id = $2 AND password_hash = $3 AND deleted_at IS NULL;

-- name: IncrementFailedLogin :exec
UPDATE sys_user SET failed_login_count = failed_login_count + 1
WHERE lower(username) = lower(sqlc.arg(username)) AND deleted_at IS NULL;

-- name: IncrementFailedLoginWithLock :exec
UPDATE sys_user SET failed_login_count = failed_login_count + 1, locked_until = $1
WHERE lower(username) = lower(sqlc.arg(username)) AND deleted_at IS NULL;

-- name: RecordLoginSuccessUser :exec
UPDATE sys_user SET failed_login_count = 0, locked_until = NULL,
  last_login_at = NOW(), last_login_ip = $1 WHERE id = $2;

-- name: InsertLoginLogFailure :exec
INSERT INTO sys_login_log (tenant_id, username, login_method, success, failure_reason, ip, user_agent)
VALUES ($1, $2, 'password', FALSE, $3, $4, $5);

-- name: InsertLoginLogSuccess :exec
INSERT INTO sys_login_log (tenant_id, user_id, username, login_method, success, ip, user_agent, created_by)
VALUES ($1, $2, $3, 'password', TRUE, $4, $5, $2);

-- name: InsertLoginLogOAuth :exec
INSERT INTO sys_login_log (tenant_id, user_id, username, login_method, success, ip, user_agent, created_by)
VALUES ($1, $2, $3, $4, TRUE, $5, $6, $2);

-- name: InsertLoginLogOAuthFailure :exec
INSERT INTO sys_login_log (tenant_id, username, login_method, success, failure_reason, ip, user_agent)
VALUES ($1, $2, $3, FALSE, $4, $5, $6);

-- name: GetUserDetail :one
-- sys_user is global, so the tenant boundary is membership. A non-null
-- tenant_id limits the row to an active member of that tenant; a NULL
-- tenant_id is the platform view. Department comes from that membership: the
-- account table no longer carries one. Disabled members are managed on the
-- member page, not here: the account actions below require an active
-- membership anyway.
SELECT u.id, m.department_id, COALESCE(d.name, '') AS department_name,
  COALESCE(d.code, '') AS department_code, u.username,
  u.nickname, u.email, u.mobile, u.gender, u.enabled, u.is_super_admin,
  u.must_change_password, u.last_login_at, u.last_login_ip, u.created_at, u.remark
FROM sys_user u
LEFT JOIN sys_tenant_member m
  ON m.user_id = u.id AND m.tenant_id = sqlc.narg('tenant_id')::bigint AND m.enabled = TRUE
LEFT JOIN sys_department d ON d.id = m.department_id AND d.deleted_at IS NULL
WHERE u.id = sqlc.arg(id) AND u.deleted_at IS NULL
  AND (
    sqlc.narg('tenant_id')::bigint IS NULL
    OR m.user_id IS NOT NULL
  );

-- name: ListUserSocialBindings :many
-- Bindings of one account for the user detail drawer. LEFT JOIN keeps a
-- binding of a soft-deleted provider visible so an operator can still remove it.
SELECT i.id, COALESCE(p.provider_type, '') AS provider_type, COALESCE(p.name, '') AS provider_name,
       i.external_user_id, i.external_username, i.external_email, i.bound_at, i.last_login_at
FROM sys_social_user i
LEFT JOIN sys_social_provider p ON p.id = i.provider_id
WHERE i.user_id = $1 AND i.user_type = 'admin'
ORDER BY i.bound_at DESC, i.id DESC;

-- name: ListActiveAdminTenants :many
-- Tenants where the account is an active administrator (enabled on both the
-- membership and — enforced by callers — the account). Read-only preview for
-- the disable confirmation; the enforcing check lives in guardLastTenantAdmin.
SELECT t.id, t.name
FROM sys_tenant_member m
INNER JOIN sys_tenant t ON t.id = m.tenant_id AND t.deleted_at IS NULL
WHERE m.user_id = $1 AND m.enabled = TRUE AND m.is_tenant_admin = TRUE
ORDER BY t.id;

-- name: ListUserTenants :many
-- Every tenant membership row for a global account, disabled memberships
-- included so the list matches membership_count. The tenant is left-joined
-- because a purged tenant row may still be referenced.
SELECT m.tenant_id,
  COALESCE(t.code, '') AS tenant_code,
  COALESCE(t.name, '') AS tenant_name,
  COALESCE(t.enabled, FALSE) AS tenant_enabled,
  (t.id IS NOT NULL AND t.deleted_at IS NULL) AS tenant_live,
  m.enabled AS member_enabled,
  m.is_tenant_admin,
  m.created_at
FROM sys_tenant_member m
LEFT JOIN sys_tenant t ON t.id = m.tenant_id
WHERE m.user_id = $1
ORDER BY m.tenant_id;

-- name: ListUserRoleIDs :many
SELECT role_id FROM sys_user_role WHERE user_id = $1 ORDER BY role_id;

-- name: ListUserPositionIDs :many
SELECT position_id FROM sys_user_position WHERE user_id = $1 ORDER BY position_id;

-- name: CreateUser :one
INSERT INTO sys_user
  (username, password_hash, nickname, email, mobile, gender, enabled,
   must_change_password, remark, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)
RETURNING id;

-- name: UpdateUser :execrows
-- updated_by is the editor. Credential operations (password reset, token
-- version, login state) deliberately leave it alone: they are recorded in the
-- operation log, and stamping them here would replace the last real editor.
UPDATE sys_user SET nickname = $1,
  email = $2, mobile = $3, gender = $4, enabled = $5, must_change_password = $6, remark = $7,
  updated_by = $8
WHERE id = $9 AND deleted_at IS NULL AND is_super_admin = FALSE;

-- name: LockUserForDelete :one
-- Delete-user is global: lock the account row so a concurrent membership insert
-- (app_guard_deleted_user_membership takes FOR SHARE on the same row) either
-- commits before the membership count or fails after the soft delete.
SELECT id, is_super_admin, deleted_at FROM sys_user
WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: UpdateUserStatus :execrows
UPDATE sys_user SET enabled = $1, updated_at = NOW(), updated_by = $3
WHERE id = $2 AND deleted_at IS NULL AND is_super_admin = FALSE;

-- name: SoftDeleteUser :execrows
UPDATE sys_user SET deleted_at = NOW(), enabled = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL AND is_super_admin = FALSE;

-- name: ResetUserPassword :execrows
UPDATE sys_user SET password_hash = $1, must_change_password = $2, password_usable = TRUE,
  password_changed_at = NOW(), failed_login_count = 0, locked_until = NULL,
  token_version = token_version + 1
WHERE id = $3 AND deleted_at IS NULL AND is_super_admin = FALSE;

-- name: ClearFailedLogin :exec
UPDATE sys_user SET failed_login_count = 0, locked_until = NULL, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: BumpUserTokenVersion :exec
UPDATE sys_user SET token_version = token_version + 1, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: DeleteUserRoles :exec
DELETE FROM sys_user_role WHERE user_id = $1;

-- name: DeleteUserPositions :exec
DELETE FROM sys_user_position WHERE user_id = $1;

-- name: InsertUserPosition :exec
INSERT INTO sys_user_position (user_id, position_id, created_by) VALUES ($1, $2, $3);

-- name: GetUserDepartmentID :one
-- The department lives on the tenant membership, not on the global account.
SELECT m.department_id
FROM sys_user u
LEFT JOIN sys_tenant_member m
  ON m.user_id = u.id AND m.tenant_id = sqlc.arg(tenant_id)::bigint AND m.enabled = TRUE
WHERE u.id = sqlc.arg(user_id) AND u.deleted_at IS NULL;

-- name: GetUserScopeBasics :one
SELECT m.department_id, u.is_super_admin
FROM sys_user u
LEFT JOIN sys_tenant_member m
  ON m.user_id = u.id AND m.tenant_id = sqlc.narg('tenant_id')::bigint AND m.enabled = TRUE
WHERE u.id = sqlc.arg(user_id) AND u.enabled = TRUE AND u.deleted_at IS NULL;

-- name: FindUserIDByEmail :one
-- The address is unique among live users (uk_user_email), so this returns at
-- most one row. Case-insensitive because the unique index is on lower(email)
-- and operators type addresses in any case. ORDER BY id keeps the answer stable
-- on a database that predates the index and still holds duplicates.
SELECT id FROM sys_user
WHERE lower(email) = lower($1) AND enabled = TRUE AND deleted_at IS NULL
ORDER BY id
LIMIT 1;

-- name: FindUserIDByMobile :one
SELECT id FROM sys_user WHERE mobile = $1 AND enabled = TRUE AND deleted_at IS NULL LIMIT 1;

-- name: ClearLoginState :exec
UPDATE sys_user SET failed_login_count = 0, locked_until = NULL,
  last_login_at = NOW(), last_login_ip = $1 WHERE id = $2;

-- name: CountUsersFiltered :one
-- Tenant membership is part of the filter, not a wrapper around it: sys_user is
-- a global table, so without this clause a tenant administrator would count
-- every account on the platform. A NULL tenant_id keeps the platform view.
-- Only active members count here; disabled members live on the member page,
-- where membership status (not account status) is the thing being managed.
SELECT COUNT(*) FROM sys_user u
LEFT JOIN sys_tenant_member m
  ON m.user_id = u.id AND m.tenant_id = sqlc.narg('tenant_id')::bigint AND m.enabled = TRUE
WHERE u.deleted_at IS NULL
  AND (sqlc.narg('tenant_id')::bigint IS NULL OR m.user_id IS NOT NULL)
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (
    u.username LIKE sqlc.narg('keyword_pattern')
    OR u.mobile LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('department_id')::bigint IS NULL OR m.department_id = sqlc.narg('department_id'))
  AND (sqlc.narg('enabled')::boolean IS NULL OR u.enabled = sqlc.narg('enabled'))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR u.created_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR u.created_at <= sqlc.narg('created_to'))
  AND (sqlc.narg('social_bound')::boolean IS NULL
       OR EXISTS (SELECT 1 FROM sys_social_user sb WHERE sb.user_id = u.id AND sb.user_type = 'admin') = sqlc.narg('social_bound')::boolean)
  AND (sqlc.narg('social_provider')::text IS NULL
       OR EXISTS (
         SELECT 1 FROM sys_social_user sp
         INNER JOIN sys_social_provider pr ON pr.id = sp.provider_id
         WHERE sp.user_id = u.id AND sp.user_type = 'admin' AND pr.provider_type = sqlc.narg('social_provider')::text
       ))
  AND (
    sqlc.arg('scope_all')::boolean
    OR (sqlc.narg('self_user_id')::bigint IS NOT NULL AND u.id = sqlc.narg('self_user_id'))
    OR (cardinality(COALESCE(sqlc.narg('department_ids')::bigint[], '{}'::bigint[])) > 0
        AND m.department_id = ANY(COALESCE(sqlc.narg('department_ids')::bigint[], '{}'::bigint[])))
  );

-- name: ListUsersFiltered :many
-- The department, role and position names are preset data, so they travel with
-- the codes their translation records are keyed by ("dept.<code>",
-- "role.<code>", "post.<code>"): the handler rebuilds the display strings in
-- the request language and leaves the aggregated names above as the source
-- fallback. The user's own columns (username, display name, email, mobile) are
-- never translated — they are facts the administrator typed, not preset text.
SELECT u.id, m.department_id, COALESCE(d.name, '') AS department_name,
  COALESCE(d.code, '') AS department_code, u.username, u.nickname,
  u.email, u.mobile, u.gender, u.enabled, u.is_super_admin, u.avatar_file_id, u.must_change_password,
  COALESCE((SELECT string_agg(r.name, ', ' ORDER BY r.sort)
    FROM sys_user_role ur INNER JOIN sys_role r ON r.id = ur.role_id
    WHERE ur.user_id = u.id AND r.deleted_at IS NULL), '')::text AS role_names,
  COALESCE((SELECT string_agg(p.name, ', ' ORDER BY p.sort)
    FROM sys_user_position up INNER JOIN sys_position p ON p.id = up.position_id
    WHERE up.user_id = u.id AND p.deleted_at IS NULL), '')::text AS position_names,
  COALESCE((SELECT json_agg(json_build_object('code', r.code, 'name', r.name) ORDER BY r.sort)::text
    FROM sys_user_role ur INNER JOIN sys_role r ON r.id = ur.role_id
    WHERE ur.user_id = u.id AND r.deleted_at IS NULL), '[]')::text AS roles,
  COALESCE((SELECT json_agg(json_build_object('code', p.code, 'name', p.name) ORDER BY p.sort)::text
    FROM sys_user_position up INNER JOIN sys_position p ON p.id = up.position_id
    WHERE up.user_id = u.id AND p.deleted_at IS NULL), '[]')::text AS positions,
  u.last_login_at, u.last_login_ip, u.created_at,
  (SELECT COUNT(*) FROM sys_tenant_member tm WHERE tm.user_id = u.id)::bigint AS membership_count,
  EXISTS (
    SELECT 1 FROM sys_tenant_member tm2
    WHERE tm2.user_id = u.id
      AND tm2.tenant_id = sqlc.narg('current_tenant_id')::bigint
      AND tm2.enabled = TRUE
  ) AS tenant_member,
  COALESCE((SELECT json_agg(json_build_object(
      'id', i.id,
      'providerType', COALESCE(p.provider_type, ''),
      'providerName', COALESCE(p.name, ''),
      'externalUserId', i.external_user_id,
      'externalUsername', i.external_username,
      'externalEmail', i.external_email,
      'boundAt', i.bound_at,
      'lastLoginAt', i.last_login_at
    ) ORDER BY i.bound_at DESC, i.id DESC)::text
    FROM sys_social_user i
    LEFT JOIN sys_social_provider p ON p.id = i.provider_id
    WHERE i.user_id = u.id AND i.user_type = 'admin'), '[]')::text AS social_bindings
FROM sys_user u
LEFT JOIN sys_tenant_member m
  ON m.user_id = u.id AND m.tenant_id = sqlc.narg('tenant_id')::bigint AND m.enabled = TRUE
LEFT JOIN sys_department d ON d.id = m.department_id AND d.deleted_at IS NULL
WHERE u.deleted_at IS NULL
  AND (sqlc.narg('tenant_id')::bigint IS NULL OR m.user_id IS NOT NULL)
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (
    u.username LIKE sqlc.narg('keyword_pattern')
    OR u.mobile LIKE sqlc.narg('keyword_pattern')))
  AND (sqlc.narg('department_id')::bigint IS NULL OR m.department_id = sqlc.narg('department_id'))
  AND (sqlc.narg('enabled')::boolean IS NULL OR u.enabled = sqlc.narg('enabled'))
  AND (sqlc.narg('created_from')::timestamptz IS NULL OR u.created_at >= sqlc.narg('created_from'))
  AND (sqlc.narg('created_to')::timestamptz IS NULL OR u.created_at <= sqlc.narg('created_to'))
  AND (sqlc.narg('social_bound')::boolean IS NULL
       OR EXISTS (SELECT 1 FROM sys_social_user sb WHERE sb.user_id = u.id AND sb.user_type = 'admin') = sqlc.narg('social_bound')::boolean)
  AND (sqlc.narg('social_provider')::text IS NULL
       OR EXISTS (
         SELECT 1 FROM sys_social_user sp
         INNER JOIN sys_social_provider pr ON pr.id = sp.provider_id
         WHERE sp.user_id = u.id AND sp.user_type = 'admin' AND pr.provider_type = sqlc.narg('social_provider')::text
       ))
  AND (
    sqlc.arg('scope_all')::boolean
    OR (sqlc.narg('self_user_id')::bigint IS NOT NULL AND u.id = sqlc.narg('self_user_id'))
    OR (cardinality(COALESCE(sqlc.narg('department_ids')::bigint[], '{}'::bigint[])) > 0
        AND m.department_id = ANY(COALESCE(sqlc.narg('department_ids')::bigint[], '{}'::bigint[])))
  )
ORDER BY u.id DESC
LIMIT $1 OFFSET $2;

-- name: ListNoticeTargetUsers :many
-- Every account of the current tenant, for the notice audience picker. It is
-- deliberately not a page of the admin user list: a tenant with more users than
-- one page must still be able to pick any colleague, and the oldest account —
-- usually the tenant's super administrator — is the first to fall off the end
-- of a newest-first page. Data scope is not applied either: the picker is gated
-- by the notice permission alone, so an author with a narrow scope can still
-- address the whole tenant.
SELECT u.id, u.username, u.nickname
FROM sys_user u
LEFT JOIN sys_tenant_member m
  ON m.user_id = u.id AND m.tenant_id = sqlc.narg('tenant_id')::bigint AND m.enabled = TRUE
WHERE u.deleted_at IS NULL
  AND u.enabled = TRUE
  AND (sqlc.narg('tenant_id')::bigint IS NULL OR m.user_id IS NOT NULL)
  AND (sqlc.narg('keyword_pattern')::text IS NULL OR (
    u.username LIKE sqlc.narg('keyword_pattern')
    OR u.nickname LIKE sqlc.narg('keyword_pattern')
    OR u.mobile LIKE sqlc.narg('keyword_pattern')))
ORDER BY u.id;
