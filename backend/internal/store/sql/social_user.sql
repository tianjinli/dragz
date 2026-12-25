-- Admin unbind support for the 用户管理 edit drawer. The snapshot uses a LEFT
-- JOIN so bindings of a soft-deleted provider (hidden from the list but still
-- unusable dead rows) can be cleaned up; the empty snapshot fields are fine
-- for the log.

-- name: AdminUnbindSocialUserSnapshot
SELECT i.user_id, u.username, u.password_usable, p.id, p.provider_type, p.name, i.external_user_id
FROM sys_social_user i
JOIN sys_user u ON u.id = i.user_id AND u.deleted_at IS NULL
LEFT JOIN sys_social_provider p ON p.id = i.provider_id
WHERE i.id = $1 AND i.user_type = 'admin'

-- name: AdminUnbindSocialUserMemberCount
SELECT COUNT(*) FROM sys_tenant_member WHERE user_id = $1

-- Mirrors the sqlc CountUserIdentitiesByUser used by the self-service unbind,
-- kept raw here so the admin path runs inside the same tenant/platform tx.
-- name: AdminUnbindSocialUserBindingCount
SELECT COUNT(*) FROM sys_social_user WHERE user_id = $1 AND user_type = 'admin'

-- name: AdminUnbindSocialUserDelete
DELETE FROM sys_social_user WHERE id = $1 AND user_type = 'admin'
