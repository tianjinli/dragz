-- name: SignupTenantInsertSysTenant
INSERT INTO sys_tenant (code, name, enabled, slug)
VALUES ($1, $2, TRUE, $3)
RETURNING id

-- name: SignupTenantInsertSysUser
INSERT INTO sys_user (username, password_hash, nickname, email, mobile, enabled, must_change_password)
VALUES ($1, $2, $3, $4, $5, TRUE, FALSE)
RETURNING id

-- name: SignupTenantInsertSysTenantMember
INSERT INTO sys_tenant_member (tenant_id, user_id, is_tenant_admin, enabled)
VALUES ($1, $2, TRUE, TRUE)

-- name: SignupTenantInsertSysUserRole
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
VALUES ($1, $2, $3, $4) ON CONFLICT (user_id, role_id) DO NOTHING

-- name: SignupTenantUpdateSysTenantQuota
UPDATE sys_tenant_quota SET used_value = 1, updated_at = NOW()
WHERE tenant_id = $1 AND quota_key = 'seats'

-- name: provisionTenantInsertSysRole
INSERT INTO sys_role (tenant_id, code, name, data_scope, sort, enabled, is_system, remark)
VALUES ($1, 'tenant_admin', '租户管理员', 0, 0, TRUE, TRUE, '租户内置管理员角色')
RETURNING id

-- name: resolveProvisionPlanIDSelectSysPlan
SELECT id FROM sys_plan WHERE id = $1 AND enabled = TRUE

-- name: resolveProvisionPlanIDSelectSysPlan2
SELECT id FROM sys_plan WHERE enabled = TRUE

-- name: resolveProvisionPlanIDSelectSysPlan3
SELECT id FROM sys_plan WHERE enabled = TRUE ORDER BY sort, id LIMIT 1

-- name: provisionSubscriptionInsertSysTenantSubscription
INSERT INTO sys_tenant_subscription
  (tenant_id, plan_id, status, trial_ends_at, ended_at, plan_version_id, plan_snapshot)
VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)

-- name: planSnapshotForSelectSysPlan
SELECT code, name, version FROM sys_plan WHERE id = $1

-- name: planSnapshotForInsertSysPlanVersion
INSERT INTO sys_plan_version (plan_id, version, snapshot, created_by)
VALUES ($1, $2, $3::jsonb, $4)
ON CONFLICT (plan_id, version) DO NOTHING
RETURNING id

-- name: planSnapshotForSelectSysPlanVersion
SELECT id FROM sys_plan_version WHERE plan_id = $1 AND version = $2

-- name: buildPlanSnapshotSelectSysPlanEntitlement
SELECT entitlement_key, entitlement_value FROM sys_plan_entitlement
WHERE plan_id = $1 ORDER BY entitlement_key

-- name: createInviteTxSelectSysUser
SELECT EXISTS (
  SELECT 1
  FROM sys_user u
  INNER JOIN sys_tenant_member m ON m.user_id = u.id AND m.tenant_id = $1
  WHERE lower(u.email) = lower($2) AND u.deleted_at IS NULL
)

-- name: createInviteTxUpdateSysTenantInvite
UPDATE sys_tenant_invite SET status = 'revoked', updated_by = $3
WHERE tenant_id = $1 AND lower(email) = lower($2) AND status = 'pending' AND $2 <> ''

-- name: createInviteTxInsertSysTenantInvite
INSERT INTO sys_tenant_invite
  (tenant_id, email, invited_user_id, role_ids, department_id, position_ids, is_tenant_admin, token_hash, status, invited_by, expires_at,
   created_by, updated_by)
VALUES ($1, $2, $3, $4::bigint[], $5, $6::bigint[], $7, $8, 'pending', $9, $10, $9, $9)
RETURNING id, tenant_id, email, COALESCE(invited_user_id, 0), role_ids, department_id, position_ids, is_tenant_admin, status,
          invited_by, expires_at, accepted_by, accepted_at, created_at

-- name: assertInviteDepartmentEnabledSelectSysDepartment
SELECT enabled FROM sys_department
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL

-- name: assertInviteRoleEnabledSelectSysRole
SELECT enabled FROM sys_role
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL

-- name: assertInvitePositionEnabledSelectSysPosition
SELECT enabled FROM sys_position
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL

-- name: assertInviteRefsEnabledSelectSysDepartment
SELECT EXISTS (
  SELECT 1 FROM sys_department
  WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL AND enabled = TRUE
)

-- name: assertInviteRefsEnabledSelectSysRole
SELECT EXISTS (
  SELECT 1 FROM sys_role
  WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL AND enabled = TRUE
)

-- name: assertInviteRefsEnabledSelectSysPosition
SELECT EXISTS (
  SELECT 1 FROM sys_position
  WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL AND enabled = TRUE
)

-- name: ListInvitesDeleteSysTenantInvite
DELETE FROM sys_tenant_invite
WHERE ($1 = 0 OR tenant_id = $1)
  AND created_at < NOW() - INTERVAL '90 days'
  AND status IN ('expired', 'revoked', 'accepted')

-- name: ListInvitesSelectSysTenantInvite
SELECT COUNT(*) FROM sys_tenant_invite i
LEFT JOIN sys_user u ON u.id = i.invited_by AND u.deleted_at IS NULL
WHERE ($1 = 0 OR i.tenant_id = $1)
  AND ($2 = '' OR i.status = $2)
  AND ($3 = '' OR i.email ILIKE '%' || $3 || '%'
       OR COALESCE(NULLIF(u.nickname, ''), u.username, '') ILIKE '%' || $3 || '%')

-- name: ListInvitesSelectSysRole
SELECT i.id, i.tenant_id, i.email, COALESCE(i.invited_user_id, 0), i.role_ids, i.department_id, i.position_ids, i.is_tenant_admin,
       i.status, i.invited_by, i.expires_at, i.accepted_by, i.accepted_at, i.created_at,
       i.delivery_status, i.delivered_at, i.delivery_error,
       COALESCE((SELECT string_agg(r.name, ',' ORDER BY r.code) FROM sys_role r
                 WHERE r.id = ANY(i.role_ids) AND r.tenant_id = i.tenant_id AND r.deleted_at IS NULL), '') AS role_names,
       COALESCE((SELECT d.name FROM sys_department d
                 WHERE d.id = i.department_id AND d.tenant_id = i.tenant_id AND d.deleted_at IS NULL LIMIT 1), '') AS department_name,
       COALESCE((SELECT string_agg(p.name, ',' ORDER BY p.code) FROM sys_position p
                 WHERE p.id = ANY(i.position_ids) AND p.tenant_id = i.tenant_id AND p.deleted_at IS NULL), '') AS position_names,
       COALESCE(NULLIF(u.nickname, ''), u.username, '') AS inviter_name,
       COALESCE(t.name, '') AS tenant_name
FROM sys_tenant_invite i
LEFT JOIN sys_user u ON u.id = i.invited_by AND u.deleted_at IS NULL
LEFT JOIN sys_tenant t ON t.id = i.tenant_id
WHERE ($1 = 0 OR i.tenant_id = $1)
  AND ($2 = '' OR i.status = $2)
  AND ($3 = '' OR i.email ILIKE '%' || $3 || '%'
       OR COALESCE(NULLIF(u.nickname, ''), u.username, '') ILIKE '%' || $3 || '%')
ORDER BY i.id DESC
LIMIT $4 OFFSET $5

-- name: MarkInviteDeliveryUpdateSysTenantInvite
UPDATE sys_tenant_invite
SET delivery_status = $2,
    delivered_at = CASE WHEN $2 = $3 THEN NOW() ELSE delivered_at END,
    delivery_error = $4
WHERE id = $1

-- name: RevokeInviteUpdateSysTenantInvite
UPDATE sys_tenant_invite SET status = 'revoked', updated_by = $3
WHERE id = $1 AND tenant_id = $2 AND status = 'pending'

-- name: InviteByTokenSelectSysTenantInvite
SELECT i.id, i.tenant_id, t.name, i.email, COALESCE(i.invited_user_id, 0), i.role_ids, i.department_id, i.position_ids, i.is_tenant_admin,
       i.status, i.invited_by, i.expires_at, i.accepted_by, i.accepted_at, i.created_at
FROM sys_tenant_invite i
INNER JOIN sys_tenant t ON t.id = i.tenant_id
WHERE i.token_hash = $1

-- name: InviteNamesSelectSysUser
SELECT COALESCE(NULLIF(u.nickname, ''), u.username)
FROM sys_user u
WHERE u.id = $1 AND u.deleted_at IS NULL

-- name: InviteNamesSelectSysRole
SELECT name FROM sys_role
WHERE tenant_id = $1 AND id = ANY($2) AND deleted_at IS NULL
ORDER BY sort, id

-- name: InviteNamesSelectSysDepartment
SELECT name FROM sys_department
WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL

-- name: departmentIfEnabledSelectSysDepartment
SELECT enabled FROM sys_department
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL

-- name: AcceptInviteSelectSysTenantInvite
SELECT i.id, i.tenant_id, t.name, i.email, COALESCE(i.invited_user_id, 0), i.role_ids, i.department_id, i.position_ids, i.is_tenant_admin,
       i.status, i.invited_by, i.expires_at, i.accepted_by, i.accepted_at, i.created_at
FROM sys_tenant_invite i
INNER JOIN sys_tenant t ON t.id = i.tenant_id
WHERE i.token_hash = $1
FOR UPDATE OF i

-- name: AcceptInviteSelectSysTenantMember
SELECT EXISTS (
  SELECT 1 FROM sys_tenant_member WHERE tenant_id = $1 AND user_id = $2
)

-- name: AcceptInviteInsertSysTenantMember
INSERT INTO sys_tenant_member (tenant_id, user_id, department_id, is_tenant_admin, enabled,
  created_by, updated_by)
VALUES ($1, $2, $3, $4, TRUE, $5, $5)

-- name: AcceptInviteInsertSysUserRole
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
SELECT $1, $2, id, $4 FROM sys_role
WHERE id = $3 AND tenant_id = $1 AND deleted_at IS NULL AND enabled = TRUE
ON CONFLICT (user_id, role_id) DO NOTHING

-- name: AcceptInviteUpdateSysTenantInvite
UPDATE sys_tenant_invite
SET status = 'accepted', accepted_by = $2, accepted_at = NOW(), updated_by = $2
WHERE id = $1 AND status = 'pending'

-- name: RegisterAndAcceptInviteSelectSysTenantInvite
SELECT i.id, i.tenant_id, t.name, i.email, COALESCE(i.invited_user_id, 0), i.role_ids, i.department_id, i.position_ids, i.is_tenant_admin,
       i.status, i.invited_by, i.expires_at, i.accepted_by, i.accepted_at, i.created_at
FROM sys_tenant_invite i
INNER JOIN sys_tenant t ON t.id = i.tenant_id
WHERE i.token_hash = $1
FOR UPDATE OF i

-- name: RegisterAndAcceptInviteSelectSysUser
SELECT id FROM sys_user
WHERE lower(email) = lower($1) AND deleted_at IS NULL
LIMIT 1

-- name: RegisterAndAcceptInviteInsertSysUser
INSERT INTO sys_user (username, password_hash, nickname, email, enabled, must_change_password)
VALUES ($1, $2, $3, $4, TRUE, FALSE)
RETURNING id

-- name: RegisterAndAcceptInviteInsertSysTenantMember
INSERT INTO sys_tenant_member (tenant_id, user_id, department_id, is_tenant_admin, enabled,
  created_by, updated_by)
VALUES ($1, $2, $3, $4, TRUE, $5, $5)

-- name: RegisterAndAcceptInviteInsertSysUserRole
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
SELECT $1, $2, id, $4 FROM sys_role
WHERE id = $3 AND tenant_id = $1 AND deleted_at IS NULL AND enabled = TRUE
ON CONFLICT (user_id, role_id) DO NOTHING

-- name: RegisterAndAcceptInviteUpdateSysTenantInvite
UPDATE sys_tenant_invite
SET status = 'accepted', accepted_by = $2, accepted_at = NOW(), updated_by = $2
WHERE id = $1 AND status = 'pending'

-- name: ExpireInvitesUpdateSysTenantInvite
UPDATE sys_tenant_invite SET status = 'expired'
WHERE status = 'pending' AND expires_at <= NOW()

-- name: ListMembersSelectSysUserRole
SELECT m.user_id, u.username, u.nickname, u.email, u.mobile, u.avatar_file_id, m.department_id,
       m.is_tenant_admin, m.enabled, m.created_at,
       COALESCE((
         SELECT string_agg(r.code, ',' ORDER BY r.code)
         FROM sys_user_role ur
         INNER JOIN sys_role r ON r.id = ur.role_id AND r.deleted_at IS NULL
         WHERE ur.user_id = m.user_id AND ur.tenant_id = m.tenant_id
       ), '') AS role_codes,
       COALESCE((
         SELECT string_agg(r.name, ',' ORDER BY r.code)
         FROM sys_user_role ur
         INNER JOIN sys_role r ON r.id = ur.role_id AND r.deleted_at IS NULL
         WHERE ur.user_id = m.user_id AND ur.tenant_id = m.tenant_id
       ), '') AS role_names,
       COALESCE((
         SELECT d.name
         FROM sys_department d
         WHERE d.id = m.department_id AND d.tenant_id = m.tenant_id AND d.deleted_at IS NULL
         LIMIT 1
       ), '') AS dept_name,
       COALESCE((
         SELECT string_agg(p.name, ',' ORDER BY p.code)
         FROM sys_user_position up
         INNER JOIN sys_position p ON p.id = up.position_id AND p.deleted_at IS NULL
         WHERE up.user_id = m.user_id AND up.tenant_id = m.tenant_id
       ), '') AS post_names,
       COALESCE((
         SELECT string_agg(p.id::text, ',' ORDER BY p.code)
         FROM sys_user_position up
         INNER JOIN sys_position p ON p.id = up.position_id AND p.deleted_at IS NULL
         WHERE up.user_id = m.user_id AND up.tenant_id = m.tenant_id
       ), '') AS post_ids
FROM sys_tenant_member m
INNER JOIN sys_user u ON u.id = m.user_id AND u.deleted_at IS NULL
WHERE m.tenant_id = $1
  AND ($2::boolean
       OR ($3::bigint IS NOT NULL AND m.user_id = $3::bigint)
       OR m.department_id = ANY($4::bigint[]))
ORDER BY m.created_at DESC, m.user_id DESC

-- name: UpdateMemberSelectSysTenantMember
SELECT is_tenant_admin, department_id FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2

-- name: UpdateMemberUpdateSysTenantMember
UPDATE sys_tenant_member SET enabled = $3, updated_at = NOW(), updated_by = $4
WHERE tenant_id = $1 AND user_id = $2

-- name: UpdateMemberUpdateSysTenantMember2
UPDATE sys_tenant_member SET is_tenant_admin = $3, updated_at = NOW(), updated_by = $4
WHERE tenant_id = $1 AND user_id = $2

-- name: UpdateMemberUpdateSysTenantMember3
UPDATE sys_tenant_member SET department_id = $3, updated_at = NOW(), updated_by = $4
WHERE tenant_id = $1 AND user_id = $2

-- name: UpdateMemberDeleteSysUserPosition
DELETE FROM sys_user_position WHERE tenant_id = $1 AND user_id = $2

-- name: UpdateMemberSelectSysTenantMember2
SELECT is_tenant_admin FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2

-- name: UpdateMemberDeleteSysUserRole
DELETE FROM sys_user_role WHERE tenant_id = $1 AND user_id = $2

-- name: UpdateMemberInsertSysUserRole
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
SELECT $1, $2, id, $4 FROM sys_role
WHERE id = $3 AND tenant_id = $1 AND deleted_at IS NULL
ON CONFLICT (user_id, role_id) DO NOTHING

-- name: UpdateMemberSelectSysTenantMember3
SELECT is_tenant_admin FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2

-- name: removeMemberTxSelectSysTenantMember
SELECT is_tenant_admin FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2

-- name: removeMemberTxDeleteSysUserRole
DELETE FROM sys_user_role WHERE tenant_id = $1 AND user_id = $2

-- name: removeMemberTxDeleteSysUserPosition
DELETE FROM sys_user_position WHERE tenant_id = $1 AND user_id = $2

-- name: removeMemberTxDeleteSysTenantMember
DELETE FROM sys_tenant_member WHERE tenant_id = $1 AND user_id = $2

-- name: removeMemberTxUpdateSysTenantQuota
UPDATE sys_tenant_quota
SET used_value = GREATEST(used_value - 1, 0), updated_at = NOW()
WHERE tenant_id = $1 AND quota_key = 'seats'

-- name: removeMemberTxUpdateSysTenantInvite
UPDATE sys_tenant_invite SET status = 'revoked', updated_by = $3
WHERE tenant_id = $1 AND status = 'pending'
  AND (invited_user_id = $2
       OR (email <> '' AND lower(email) = (SELECT lower(email) FROM sys_user WHERE id = $2)))

-- name: revokeTenantSessionsUpdateSysRefreshToken
UPDATE sys_refresh_token
SET revoked_at = COALESCE(revoked_at, NOW()),
    revoke_reason = CASE WHEN revoked_at IS NULL THEN $3 ELSE revoke_reason END
WHERE user_id = $1 AND tenant_id = $2 AND revoked_at IS NULL

-- name: lockTenantMembershipSelect
SELECT pg_advisory_xact_lock($1)

-- name: lockMemberSelectSysTenantMember
SELECT user_id FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2 FOR UPDATE

-- name: ensureOtherAdminSelectSysTenantMember
SELECT COUNT(*) FROM sys_tenant_member m
INNER JOIN sys_user u ON u.id = m.user_id AND u.deleted_at IS NULL AND u.enabled = TRUE
WHERE m.tenant_id = $1 AND m.user_id <> $2 AND m.enabled = TRUE AND m.is_tenant_admin = TRUE

-- name: guardLastTenantAdminSelectSysUser
SELECT enabled FROM sys_user WHERE id = $1 AND deleted_at IS NULL

-- name: guardLastTenantAdminSelect
SELECT set_config('app.rls_bypass', $1, true)

-- name: guardLastTenantAdminSelect2
SELECT set_config('app.rls_bypass', $1, true)

-- name: guardLastTenantAdminSelectSysTenantMember
SELECT tenant_id FROM sys_tenant_member
WHERE user_id = $1 AND enabled = TRUE AND is_tenant_admin = TRUE
ORDER BY tenant_id

-- name: guardLastTenantAdminSelectSysTenantMember2
SELECT COUNT(*) FROM sys_tenant_member m
WHERE m.user_id = $1 AND m.enabled = TRUE AND m.is_tenant_admin = TRUE
  AND NOT EXISTS (
    SELECT 1 FROM sys_tenant_member m2
    INNER JOIN sys_user u2 ON u2.id = m2.user_id
         AND u2.deleted_at IS NULL AND u2.enabled = TRUE
    WHERE m2.tenant_id = m.tenant_id AND m2.user_id <> m.user_id
      AND m2.enabled = TRUE AND m2.is_tenant_admin = TRUE
  )

-- name: consumeSeatSelectSysTenantQuota
SELECT used_value, limit_value FROM sys_tenant_quota
WHERE tenant_id = $1 AND quota_key = 'seats' FOR UPDATE

-- name: consumeSeatUpdateSysTenantQuota
UPDATE sys_tenant_quota SET used_value = used_value + 1, updated_at = NOW()
WHERE tenant_id = $1 AND quota_key = 'seats'

-- name: AddUsageInsertSysUsageCounter
INSERT INTO sys_usage_counter (tenant_id, quota_key, period_key, used_value)
VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id, quota_key, period_key) DO UPDATE
SET used_value = sys_usage_counter.used_value + EXCLUDED.used_value,
    updated_at = NOW()
RETURNING used_value

-- name: UsageSelectSysUsageCounter
SELECT used_value FROM sys_usage_counter
WHERE tenant_id = $1 AND quota_key = $2 AND period_key = $3

-- name: QuotaLimitSelectSysTenantQuota
SELECT limit_value FROM sys_tenant_quota WHERE tenant_id = $1 AND quota_key = $2

-- name: applyInvitePositionsInsertSysUserPosition
INSERT INTO sys_user_position (tenant_id, user_id, position_id, created_by)
SELECT $1, $2, id, $4 FROM sys_position
WHERE id = $3 AND tenant_id = $1 AND deleted_at IS NULL AND enabled = TRUE
ON CONFLICT (user_id, position_id) DO NOTHING

-- name: ListInviteCandidatesSelectSysUser
SELECT u.id, u.username, COALESCE(u.nickname, ''), COALESCE(u.email, '')
FROM sys_user u
WHERE u.deleted_at IS NULL AND u.enabled = TRUE
  AND NOT EXISTS (
    SELECT 1 FROM sys_tenant_member m
    WHERE m.tenant_id = $1 AND m.user_id = u.id
  )
  AND (
    $2 = '' OR u.username ILIKE '%' || $2 || '%'
    OR COALESCE(u.nickname, '') ILIKE '%' || $2 || '%'
    OR COALESCE(u.email, '') ILIKE '%' || $2 || '%'
  )
ORDER BY u.username
LIMIT $3

-- name: NotifyInviteUserSelectSysNotification
SELECT id FROM sys_notification
WHERE user_id = $1 AND biz_type = 'tenant_invite' AND biz_id = $2
LIMIT 1

-- name: NotifyInviteUserInsertSysNotification
INSERT INTO sys_notification (tenant_id, user_id, channel, title, content, biz_type, biz_id)
VALUES ($1, $2, 'invite', $3, $4, 'tenant_invite', $5)

