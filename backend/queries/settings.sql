-- name: GetConfigValue :one
SELECT config_value FROM sys_config WHERE config_key = $1;

-- Effective value for one tenant: COALESCE(tenant override, platform value).
-- The tenant id is an explicit parameter because platform routes run with RLS
-- bypass and must never leak another tenant's override. The gate lives in the
-- join condition, so a non-overridable key always resolves to the platform row
-- even if a stale override row exists.
-- name: GetEffectiveConfigValue :one
SELECT COALESCE(tc.config_value, c.config_value) AS config_value
FROM sys_config c
LEFT JOIN sys_tenant_config tc
  ON tc.config_key = c.config_key AND tc.tenant_id = $2 AND c.tenant_overridable
WHERE c.config_key = $1;

-- name: GetTenantConfigValue :one
SELECT config_value FROM sys_tenant_config WHERE tenant_id = $1 AND config_key = $2;

-- name: UpsertTenantConfig :exec
INSERT INTO sys_tenant_config (tenant_id, config_group, config_key, config_value, updated_by)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, config_key) DO UPDATE
SET config_value = EXCLUDED.config_value, updated_at = NOW(), updated_by = EXCLUDED.updated_by;

-- name: DeleteTenantConfig :execrows
DELETE FROM sys_tenant_config WHERE tenant_id = $1 AND config_key = $2;

-- name: ListTenantOverridableConfigs :many
SELECT c.id, c.config_group, c.config_key, c.name, c.value_type,
  c.config_value AS platform_value,
  COALESCE(c.default_value, '') AS default_value,
  c.is_secret, c.is_readonly, c.effect_mode, c.remark,
  c.owner_plugin, c.plugin_meta,
  tc.config_value AS override_value,
  (tc.config_value IS NOT NULL)::BOOL AS overridden,
  COALESCE(tc.config_value, c.config_value) AS effective_value,
  COALESCE(tc.updated_at, c.updated_at) AS updated_at
FROM sys_config c
LEFT JOIN sys_tenant_config tc
  ON tc.config_key = c.config_key AND tc.tenant_id = $1
WHERE c.tenant_overridable = TRUE
  AND (c.owner_plugin = '' OR EXISTS (
    SELECT 1 FROM sys_plugin p WHERE p.plugin_id = c.owner_plugin AND p.enabled
  ))
ORDER BY c.config_group, c.id;

-- name: GetFeatureConfigValue :one
SELECT config_value FROM sys_config
WHERE config_key = $1 AND config_group = 'feature';

-- name: ListAllConfigs :many
SELECT id, config_group, config_key, name, value_type, config_value,
  COALESCE(default_value, '') AS default_value, is_secret, is_readonly, tenant_overridable, effect_mode, remark,
  owner_plugin, plugin_meta, updated_at
FROM sys_config
ORDER BY config_group, id;

-- name: ListConfigsByGroup :many
SELECT id, config_group, config_key, name, value_type, config_value,
  COALESCE(default_value, '') AS default_value, is_secret, is_readonly, tenant_overridable, effect_mode, remark,
  owner_plugin, plugin_meta, updated_at
FROM sys_config
WHERE config_group = $1
ORDER BY config_group, id;

-- Public view for one tenant: every config with the gated tenant override
-- merged into config_value. Same column shape as ListAllConfigs.
-- name: ListEffectiveConfigs :many
SELECT c.id, c.config_group, c.config_key, c.name, c.value_type,
  COALESCE(tc.config_value, c.config_value) AS config_value,
  COALESCE(c.default_value, '') AS default_value,
  c.is_secret, c.is_readonly, c.tenant_overridable, c.effect_mode, c.remark,
  c.owner_plugin, c.plugin_meta,
  COALESCE(tc.updated_at, c.updated_at) AS updated_at
FROM sys_config c
LEFT JOIN sys_tenant_config tc
  ON tc.config_key = c.config_key AND tc.tenant_id = $1 AND c.tenant_overridable
WHERE c.owner_plugin = '' OR EXISTS (
  SELECT 1 FROM sys_plugin p WHERE p.plugin_id = c.owner_plugin AND p.enabled
)
ORDER BY c.config_group, c.id;

-- name: GetConfigByKey :one
SELECT id, config_group, config_key, name, value_type,
  config_value, COALESCE(default_value, '') AS default_value, is_secret, is_readonly, tenant_overridable, effect_mode,
  remark, owner_plugin, plugin_meta, updated_at
FROM sys_config
WHERE config_key = $1
  AND (owner_plugin = '' OR EXISTS (
    SELECT 1 FROM sys_plugin p WHERE p.plugin_id = owner_plugin AND p.enabled
  ));

-- name: GetConfigByKeyForUpdate :one
SELECT id, config_group, config_key, name, value_type,
  config_value, COALESCE(default_value, '') AS default_value, is_secret, is_readonly, tenant_overridable, effect_mode,
  remark, owner_plugin, plugin_meta, updated_at
FROM sys_config
WHERE config_key = $1
  AND (owner_plugin = '' OR EXISTS (
    SELECT 1 FROM sys_plugin p WHERE p.plugin_id = owner_plugin AND p.enabled
  ))
FOR UPDATE;

-- name: UpdateConfigValue :exec
UPDATE sys_config SET config_value = $1, updated_by = $3 WHERE config_key = $2;

-- name: InsertConfigLog :exec
INSERT INTO sys_config_log (tenant_id, config_type, config_key, operator_id, before_json, after_json, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $4);

-- name: ListAuthProviders :many
SELECT id, user_type, provider_type, name, remark, client_id,
  client_secret_encrypted, authorization_url, token_url, user_info_url, agent_id,
  callback_url, scopes, enabled, sort, updated_at
FROM sys_social_provider
WHERE deleted_at IS NULL
ORDER BY sort, id;

-- name: GetAuthProviderUserType :one
SELECT user_type FROM sys_social_provider
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetAuthProviderSecret :one
SELECT client_secret_encrypted FROM sys_social_provider
WHERE id = $1 AND deleted_at IS NULL;

-- name: CreateAuthProvider :one
INSERT INTO sys_social_provider
  (user_type, provider_type, name, remark, client_id, client_secret_encrypted, authorization_url,
   token_url, user_info_url, agent_id, callback_url, scopes,
   enabled, sort, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $15)
RETURNING id;

-- name: UpdateAuthProviderStatus :execrows
UPDATE sys_social_provider SET enabled = $1, updated_by = $3
WHERE id = $2 AND deleted_at IS NULL;

-- name: UpdateAuthProvider :execrows
UPDATE sys_social_provider SET provider_type = $1, name = $2, remark = $3, client_id = $4,
  authorization_url = $5, token_url = $6, user_info_url = $7, agent_id = $8,
  callback_url = $9, scopes = $10,
  enabled = $11, sort = $12, updated_by = $13
WHERE id = $14 AND deleted_at IS NULL;

-- name: UpdateAuthProviderWithSecret :execrows
UPDATE sys_social_provider SET provider_type = $1, name = $2, remark = $3, client_id = $4,
  authorization_url = $5, token_url = $6, user_info_url = $7, agent_id = $8,
  callback_url = $9, scopes = $10,
  enabled = $11, sort = $12, client_secret_encrypted = $13, updated_by = $14
WHERE id = $15 AND deleted_at IS NULL;

-- name: UpdateAuthProviderCallbackURL :execrows
-- The callback URL is derived from the request origin + provider id after
-- insert when the operator leaves it empty, so the id it embeds always exists.
UPDATE sys_social_provider SET callback_url = $1, updated_by = $3
WHERE id = $2 AND deleted_at IS NULL;

-- name: CountUserIdentitiesByProvider :one
SELECT COUNT(*) FROM sys_social_user WHERE provider_id = $1;

-- name: SoftDeleteAuthProvider :execrows
UPDATE sys_social_provider SET deleted_at = NOW(), enabled = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListStorageConfigs :many
SELECT id, name, storage_type, endpoint, bucket, region,
  COALESCE(access_key_encrypted, '') AS access_key_encrypted,
  COALESCE(secret_key_encrypted, '') AS secret_key_encrypted, base_path,
  public_base_url, use_https, private_access, max_file_size,
  COALESCE(allowed_extensions, '') AS allowed_extensions,
  is_default, path_style, enabled, updated_at
FROM sys_storage_config
WHERE deleted_at IS NULL
ORDER BY id;

-- name: GetStorageSecrets :one
SELECT access_key_encrypted, secret_key_encrypted
FROM sys_storage_config WHERE id = $1 AND deleted_at IS NULL;

-- name: GetStorageConfigByID :one
SELECT id, name, storage_type, endpoint, bucket, region,
  COALESCE(access_key_encrypted, '') AS access_key_encrypted,
  COALESCE(secret_key_encrypted, '') AS secret_key_encrypted, base_path,
  public_base_url, use_https, private_access, max_file_size,
  COALESCE(allowed_extensions, '') AS allowed_extensions,
  is_default, path_style, enabled, updated_at
FROM sys_storage_config
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetDefaultStorageConfig :one
SELECT id, name, storage_type, endpoint, bucket, region,
  COALESCE(access_key_encrypted, '') AS access_key_encrypted,
  COALESCE(secret_key_encrypted, '') AS secret_key_encrypted, base_path,
  public_base_url, use_https, private_access, max_file_size,
  COALESCE(allowed_extensions, '') AS allowed_extensions,
  is_default, path_style, enabled, updated_at
FROM sys_storage_config
WHERE is_default = TRUE AND enabled = TRUE AND deleted_at IS NULL
LIMIT 1;

-- name: ClearDefaultStorageConfigs :exec
UPDATE sys_storage_config SET is_default = FALSE WHERE deleted_at IS NULL;

-- name: ClearOtherDefaultStorageConfigs :exec
UPDATE sys_storage_config SET is_default = FALSE WHERE id <> $1 AND deleted_at IS NULL;

-- name: UpdateStorageConfigStatus :execrows
UPDATE sys_storage_config SET enabled = $2, updated_by = $3, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: SetStorageConfigDefault :execrows
UPDATE sys_storage_config SET is_default = TRUE, updated_by = $2, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL AND enabled = TRUE;

-- name: CreateStorageConfig :one
INSERT INTO sys_storage_config
  (name, storage_type, endpoint, bucket, region, access_key_encrypted, secret_key_encrypted,
   base_path, public_base_url, use_https, private_access, max_file_size,
   allowed_extensions, is_default, path_style, enabled, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $17)
RETURNING id;

-- name: UpdateStorageConfig :execrows
UPDATE sys_storage_config SET name = $1, storage_type = $2, endpoint = $3, bucket = $4,
  region = $5, base_path = $6, public_base_url = $7, use_https = $8, private_access = $9,
  max_file_size = $10, allowed_extensions = $11, is_default = $12, path_style = $13, enabled = $14,
  updated_by = $15
WHERE id = $16 AND deleted_at IS NULL;

-- name: UpdateStorageConfigWithAccessKey :execrows
UPDATE sys_storage_config SET name = $1, storage_type = $2, endpoint = $3, bucket = $4,
  region = $5, base_path = $6, public_base_url = $7, use_https = $8, private_access = $9,
  max_file_size = $10, allowed_extensions = $11, is_default = $12, path_style = $13, enabled = $14,
  access_key_encrypted = $15, updated_by = $16
WHERE id = $17 AND deleted_at IS NULL;

-- name: UpdateStorageConfigWithSecretKey :execrows
UPDATE sys_storage_config SET name = $1, storage_type = $2, endpoint = $3, bucket = $4,
  region = $5, base_path = $6, public_base_url = $7, use_https = $8, private_access = $9,
  max_file_size = $10, allowed_extensions = $11, is_default = $12, path_style = $13, enabled = $14,
  secret_key_encrypted = $15, updated_by = $16
WHERE id = $17 AND deleted_at IS NULL;

-- name: UpdateStorageConfigWithBothKeys :execrows
UPDATE sys_storage_config SET name = $1, storage_type = $2, endpoint = $3, bucket = $4,
  region = $5, base_path = $6, public_base_url = $7, use_https = $8, private_access = $9,
  max_file_size = $10, allowed_extensions = $11, is_default = $12, path_style = $13, enabled = $14,
  access_key_encrypted = $15, secret_key_encrypted = $16, updated_by = $17
WHERE id = $18 AND deleted_at IS NULL;

-- name: GetStorageDeleteChecks :one
SELECT s.is_default,
  (SELECT COUNT(*) FROM sys_file WHERE storage_id = s.id AND deleted_at IS NULL) AS file_count
FROM sys_storage_config s
WHERE s.id = $1 AND s.deleted_at IS NULL;

-- name: SoftDeleteStorageConfig :execrows
UPDATE sys_storage_config SET deleted_at = NOW(), enabled = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListMailConfigs :many
SELECT id, name, smtp_host, smtp_port, encryption, username,
  COALESCE(password_encrypted, '') AS password_encrypted, sender_name,
  sender_email, is_default, enabled, updated_at
FROM sys_mail_config
WHERE deleted_at IS NULL
ORDER BY id;

-- name: GetMailConfigByID :one
SELECT id, name, smtp_host, smtp_port, encryption, username,
  COALESCE(password_encrypted, '') AS password_encrypted, sender_name,
  sender_email, is_default, enabled, updated_at
FROM sys_mail_config
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetDefaultMailConfig :one
SELECT id, name, smtp_host, smtp_port, encryption, username,
  COALESCE(password_encrypted, '') AS password_encrypted, sender_name,
  sender_email, is_default, enabled, updated_at
FROM sys_mail_config
WHERE is_default = TRUE AND enabled = TRUE AND deleted_at IS NULL
LIMIT 1;

-- name: GetMailConfigPassword :one
SELECT COALESCE(password_encrypted, '') AS password_encrypted
FROM sys_mail_config WHERE id = $1 AND deleted_at IS NULL;

-- name: ClearDefaultMailConfigs :exec
UPDATE sys_mail_config SET is_default = FALSE WHERE deleted_at IS NULL;

-- name: ClearOtherDefaultMailConfigs :exec
UPDATE sys_mail_config SET is_default = FALSE WHERE id <> $1 AND deleted_at IS NULL;

-- name: UnsetMailConfigDefault :execrows
UPDATE sys_mail_config SET is_default = FALSE, updated_by = $2, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL AND is_default = TRUE;

-- name: UpdateMailConfigStatus :execrows
UPDATE sys_mail_config SET enabled = $2, updated_by = $3, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: SetMailConfigDefault :execrows
UPDATE sys_mail_config SET is_default = TRUE, updated_by = $2, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL AND enabled = TRUE;

-- name: CreateMailConfig :one
INSERT INTO sys_mail_config
  (name, smtp_host, smtp_port, encryption, username, password_encrypted,
   sender_name, sender_email, is_default, enabled, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11)
RETURNING id;

-- name: UpdateMailConfig :execrows
UPDATE sys_mail_config SET name = $1, smtp_host = $2, smtp_port = $3,
  encryption = $4, username = $5, sender_name = $6, sender_email = $7,
  is_default = $8, enabled = $9, updated_by = $10
WHERE id = $11 AND deleted_at IS NULL;

-- name: UpdateMailConfigWithPassword :execrows
UPDATE sys_mail_config SET name = $1, smtp_host = $2, smtp_port = $3,
  encryption = $4, username = $5, password_encrypted = $6, sender_name = $7,
  sender_email = $8, is_default = $9, enabled = $10, updated_by = $11
WHERE id = $12 AND deleted_at IS NULL;

-- name: SoftDeleteMailConfig :execrows
UPDATE sys_mail_config SET deleted_at = NOW(), enabled = FALSE,
  is_default = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;

-- name: ListSmsConfigs :many
SELECT id, name, provider,
  COALESCE(access_key_encrypted, '') AS access_key_encrypted,
  COALESCE(secret_key_encrypted, '') AS secret_key_encrypted,
  sign_name, template_id, COALESCE(app_id, '') AS app_id, region, endpoint, is_default, enabled, updated_at
FROM sys_sms_config
WHERE deleted_at IS NULL
ORDER BY id;

-- name: GetSmsConfigByID :one
SELECT id, name, provider,
  COALESCE(access_key_encrypted, '') AS access_key_encrypted,
  COALESCE(secret_key_encrypted, '') AS secret_key_encrypted,
  sign_name, template_id, COALESCE(app_id, '') AS app_id, region, endpoint, is_default, enabled, updated_at
FROM sys_sms_config
WHERE id = $1 AND deleted_at IS NULL;

-- name: GetDefaultSmsConfig :one
SELECT id, name, provider,
  COALESCE(access_key_encrypted, '') AS access_key_encrypted,
  COALESCE(secret_key_encrypted, '') AS secret_key_encrypted,
  sign_name, template_id, COALESCE(app_id, '') AS app_id, region, endpoint, is_default, enabled, updated_at
FROM sys_sms_config
WHERE is_default = TRUE AND enabled = TRUE AND deleted_at IS NULL
LIMIT 1;

-- name: GetSmsConfigSecrets :one
SELECT access_key_encrypted, secret_key_encrypted
FROM sys_sms_config WHERE id = $1 AND deleted_at IS NULL;

-- name: ClearDefaultSmsConfigs :exec
UPDATE sys_sms_config SET is_default = FALSE WHERE deleted_at IS NULL;

-- name: ClearOtherDefaultSmsConfigs :exec
UPDATE sys_sms_config SET is_default = FALSE WHERE id <> $1 AND deleted_at IS NULL;

-- name: UnsetSmsConfigDefault :execrows
UPDATE sys_sms_config SET is_default = FALSE, updated_by = $2, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL AND is_default = TRUE;

-- name: UpdateSmsConfigStatus :execrows
UPDATE sys_sms_config SET enabled = $2, updated_by = $3, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: SetSmsConfigDefault :execrows
UPDATE sys_sms_config SET is_default = TRUE, updated_by = $2, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL AND enabled = TRUE;

-- name: CreateSmsConfig :one
INSERT INTO sys_sms_config
  (name, provider, access_key_encrypted, secret_key_encrypted, sign_name,
   template_id, app_id, region, endpoint, is_default, enabled, created_by, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12)
RETURNING id;

-- name: UpdateSmsConfig :execrows
UPDATE sys_sms_config SET name = $1, provider = $2, sign_name = $3,
  template_id = $4, app_id = $5, region = $6, endpoint = $7,
  is_default = $8, enabled = $9, updated_by = $10
WHERE id = $11 AND deleted_at IS NULL;

-- name: UpdateSmsConfigWithSecrets :execrows
UPDATE sys_sms_config SET name = $1, provider = $2,
  access_key_encrypted = $3, secret_key_encrypted = $4,
  sign_name = $5, template_id = $6, app_id = $7, region = $8, endpoint = $9,
  is_default = $10, enabled = $11, updated_by = $12
WHERE id = $13 AND deleted_at IS NULL;

-- name: SoftDeleteSmsConfig :execrows
UPDATE sys_sms_config SET deleted_at = NOW(), enabled = FALSE,
  is_default = FALSE, updated_by = $2
WHERE id = $1 AND deleted_at IS NULL;
