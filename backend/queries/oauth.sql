-- Every admin-side provider/binding query below pins user_type = 'admin'.
-- Core sys_social_provider / sys_social_user are shared with the member plugin
-- (user_type = 'member'); without the filter, member rows would leak into the
-- admin login/binding flows and collide on polymorphic user_id.

-- name: ListPublicAuthProviders :many
SELECT id, provider_type, name, sort
FROM sys_social_provider
WHERE enabled = TRUE
  AND deleted_at IS NULL
  AND user_type = 'admin'
  AND NULLIF(TRIM(client_id), '') IS NOT NULL
  AND NULLIF(TRIM(client_secret_encrypted), '') IS NOT NULL
  -- 微信/钉钉/飞书/企业微信/Apple 走厂商默认端点（见 oauth_adapters.go 的
  -- *Default 常量），端点留空是合法配置，不能因此把它们从登录页过滤掉。
  AND (provider_type IN ('wechat', 'dingtalk', 'feishu', 'wecom', 'apple')
       OR (NULLIF(TRIM(authorization_url), '') IS NOT NULL
           AND NULLIF(TRIM(token_url), '') IS NOT NULL))
ORDER BY sort, id;

-- ListSocialProviders backs the personal center's "社交绑定" page: unlike the
-- login page's ListPublicAuthProviders it also returns disabled configs, so
-- the page can keep them listed with binding turned off instead of hiding them.
-- name: ListSocialProviders :many
SELECT id, provider_type, name, remark, sort, enabled
FROM sys_social_provider
WHERE deleted_at IS NULL
  AND user_type = 'admin'
ORDER BY sort, id;

-- name: GetActiveAuthProvider :one
SELECT id, provider_type, name, client_id,
  client_secret_encrypted, authorization_url, token_url, user_info_url, agent_id,
  callback_url, scopes, enabled, sort, updated_at
FROM sys_social_provider
WHERE id = $1 AND enabled = TRUE AND deleted_at IS NULL AND user_type = 'admin';

-- name: GetUserIdentityUserID :one
SELECT user_id FROM sys_social_user
WHERE provider_id = $1 AND external_user_id = $2 AND user_type = 'admin';

-- name: InsertUserIdentity :exec
INSERT INTO sys_social_user
  (user_type, user_id, provider_id, external_user_id, external_username, external_email, profile_json, last_login_at)
VALUES ('admin', $1, $2, $3, $4, $5, $6, NOW());

-- name: UpdateUserIdentity :exec
UPDATE sys_social_user SET external_username = $1,
  external_email = $2, profile_json = $3, last_login_at = NOW()
WHERE provider_id = $4 AND external_user_id = $5 AND user_type = 'admin';

-- ListUserIdentitiesByUser renders the personal center's "社交绑定" block.
-- The provider join supplies the display name/type; a soft-deleted provider
-- keeps its bindings unusable, so those rows are hidden rather than shown.
-- name: ListUserIdentitiesByUser :many
SELECT i.id, i.provider_id, p.provider_type, p.name AS provider_name,
  i.external_username, i.external_email, i.bound_at, i.last_login_at
FROM sys_social_user i
JOIN sys_social_provider p ON p.id = i.provider_id
WHERE i.user_id = $1 AND i.user_type = 'admin' AND p.deleted_at IS NULL
ORDER BY i.id;

-- name: CountUserIdentitiesByUser :one
SELECT COUNT(*) FROM sys_social_user WHERE user_id = $1 AND user_type = 'admin';

-- :execrows keeps "no such binding (or not owned by this user)" observable
-- instead of silently succeeding on a stale UI row.
-- name: DeleteUserIdentity :execrows
DELETE FROM sys_social_user WHERE id = $1 AND user_id = $2 AND user_type = 'admin';

-- Manual binding writes the same row the login flow expects; the unique
-- constraints (uk_social_user_user / uk_social_user_external) are the
-- authority on double-binding, and the store maps their names to errors.
-- name: InsertUserIdentityBind :exec
INSERT INTO sys_social_user
  (user_type, user_id, provider_id, external_user_id, external_username, external_email, profile_json, last_login_at)
VALUES ('admin', $1, $2, $3, $4, $5, $6, NOW());
