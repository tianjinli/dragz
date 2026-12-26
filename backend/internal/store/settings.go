package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// ConfigItem is one sys_config row. A secret value is masked before it leaves the repository.
type ConfigItem struct {
	ID                uint64        `json:"id"`
	Group             string        `json:"group"`
	Key               string        `json:"key"`
	Name              string        `json:"name"`
	ValueType         string        `json:"valueType"`
	Value             string        `json:"value"`
	DefaultValue      string        `json:"defaultValue"`
	IsSecret          bool          `json:"isSecret"`
	IsReadonly        bool          `json:"isReadonly"`
	TenantOverridable bool          `json:"tenantOverridable"`
	EffectMode        string        `json:"effectMode"`
	Remark            string        `json:"remark"`
	OwnerPlugin       string        `json:"ownerPlugin"`
	Required          bool          `json:"required"`
	Min               *float64      `json:"min,omitempty"`
	Max               *float64      `json:"max,omitempty"`
	GroupLabel        string        `json:"groupLabel,omitempty"`
	NameLabels        BilingualText `json:"-"`
	RemarkLabels      BilingualText `json:"-"`
	GroupLabels       BilingualText `json:"-"`
	UpdatedAt         time.Time     `json:"updatedAt"`
}

// TenantConfigItem is one overridable sys_config row joined with the current
// tenant's override. Secret values are masked before they leave the repository.
type TenantConfigItem struct {
	ID             uint64        `json:"id"`
	Group          string        `json:"group"`
	Key            string        `json:"key"`
	Name           string        `json:"name"`
	ValueType      string        `json:"valueType"`
	PlatformValue  string        `json:"platformValue"`
	DefaultValue   string        `json:"defaultValue"`
	IsSecret       bool          `json:"isSecret"`
	IsReadonly     bool          `json:"isReadonly"`
	EffectMode     string        `json:"effectMode"`
	Remark         string        `json:"remark"`
	OwnerPlugin    string        `json:"ownerPlugin"`
	Required       bool          `json:"required"`
	Min            *float64      `json:"min,omitempty"`
	Max            *float64      `json:"max,omitempty"`
	GroupLabel     string        `json:"groupLabel,omitempty"`
	NameLabels     BilingualText `json:"-"`
	RemarkLabels   BilingualText `json:"-"`
	GroupLabels    BilingualText `json:"-"`
	OverrideValue  string        `json:"overrideValue"`
	Overridden     bool          `json:"overridden"`
	EffectiveValue string        `json:"effectiveValue"`
	UpdatedAt      time.Time     `json:"updatedAt"`
}

// AuthProvider is one sys_social_provider row. ClientSecret holds ciphertext at
// the repository boundary; the HTTP list handler decrypts it for the edit form.
type AuthProvider struct {
	ID               uint64    `json:"id"`
	UserType         string    `json:"userType"`
	ProviderType     string    `json:"providerType"`
	Name             string    `json:"name"`
	Remark           string    `json:"remark"`
	ClientID         string    `json:"clientId"`
	ClientSecret     string    `json:"clientSecret"`
	AuthorizationURL string    `json:"authorizationUrl"`
	TokenURL         string    `json:"tokenUrl"`
	UserInfoURL      string    `json:"userInfoUrl"`
	AgentID          string    `json:"agentId"`
	CallbackURL      string    `json:"callbackUrl"`
	Scopes           string    `json:"scopes"`
	Enabled          bool      `json:"enabled"`
	Sort             int       `json:"sort"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// SaveAuthProviderInput is the payload shared by create and update. The secret arrives already encrypted.
type SaveAuthProviderInput struct {
	UserType              string
	ProviderType          string
	Name                  string
	Remark                string
	ClientID              string
	ClientSecretEncrypted string
	AuthorizationURL      string
	TokenURL              string
	UserInfoURL           string
	AgentID               string
	CallbackURL           string
	Scopes                string
	Enabled               bool
	Sort                  int
}

// StorageConfig is one sys_storage_config row. The access key and secret hold ciphertext, and the list query masks them.
type StorageConfig struct {
	ID                uint64    `json:"id"`
	Name              string    `json:"name"`
	StorageType       string    `json:"storageType"`
	Endpoint          string    `json:"endpoint"`
	Bucket            string    `json:"bucket"`
	Region            string    `json:"region"`
	AccessKey         string    `json:"accessKey"`
	SecretKey         string    `json:"secretKey"`
	BasePath          string    `json:"basePath"`
	PublicBaseURL     string    `json:"publicBaseUrl"`
	UseHTTPS          bool      `json:"useHttps"`
	PrivateAccess     bool      `json:"privateAccess"`
	MaxFileSize       uint64    `json:"maxFileSize"`
	AllowedExtensions string    `json:"allowedExtensions"`
	IsDefault         bool      `json:"isDefault"`
	PathStyle         bool      `json:"pathStyle"`
	Enabled           bool      `json:"enabled"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// SaveStorageConfigInput is the payload shared by create and update. Both keys arrive already encrypted.
type SaveStorageConfigInput struct {
	Name               string
	StorageType        string
	Endpoint           string
	Bucket             string
	Region             string
	AccessKeyEncrypted string
	SecretKeyEncrypted string
	BasePath           string
	PublicBaseURL      string
	UseHTTPS           bool
	PrivateAccess      bool
	MaxFileSize        uint64
	AllowedExtensions  string
	IsDefault          bool
	PathStyle          bool
	Enabled            bool
}

// MailConfig is one sys_mail_config row. Password always holds ciphertext at
// the repository boundary; listMailConfigsHandler decrypts it for the edit form.
type MailConfig struct {
	ID          uint64    `json:"id"`
	Name        string    `json:"name"`
	SmtpHost    string    `json:"smtpHost"`
	SmtpPort    int       `json:"smtpPort"`
	Encryption  string    `json:"encryption"`
	Username    string    `json:"username"`
	Password    string    `json:"password"`
	SenderName  string    `json:"senderName"`
	SenderEmail string    `json:"senderEmail"`
	IsDefault   bool      `json:"isDefault"`
	Enabled     bool      `json:"enabled"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// SaveMailConfigInput is the payload shared by create and update. The password
// arrives already encrypted. An empty plaintext is encrypted too, which clears
// the stored password.
type SaveMailConfigInput struct {
	Name              string
	SmtpHost          string
	SmtpPort          int
	Encryption        string
	Username          string
	PasswordEncrypted string
	SenderName        string
	SenderEmail       string
	IsDefault         bool
	Enabled           bool
}

// SmsConfig is one sys_sms_config row. AccessKey and SecretKey hold
// ciphertext at the repository boundary; listSmsConfigsHandler decrypts them
// for the edit form. Provider is one of aliyun / tencent / custom. AppID
// carries the Tencent SmsSdkAppId and is ignored by other providers.
type SmsConfig struct {
	ID         uint64    `json:"id"`
	Name       string    `json:"name"`
	Provider   string    `json:"provider"`
	AccessKey  string    `json:"accessKey"`
	SecretKey  string    `json:"secretKey"`
	SignName   string    `json:"signName"`
	TemplateID string    `json:"templateId"`
	AppID      string    `json:"appId"`
	Region     string    `json:"region"`
	Endpoint   string    `json:"endpoint"`
	IsDefault  bool      `json:"isDefault"`
	Enabled    bool      `json:"enabled"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// SaveSmsConfigInput is the payload shared by create and update. Keys arrive
// already encrypted. An empty plaintext is encrypted too, which clears it.
type SaveSmsConfigInput struct {
	Name               string
	Provider           string
	AccessKeyEncrypted string
	SecretKeyEncrypted string
	SignName           string
	TemplateID         string
	AppID              string
	Region             string
	Endpoint           string
	IsDefault          bool
	Enabled            bool
}

// LoginSecuritySettings is the resolved login policy: the security.* config keys with their defaults applied.
type LoginSecuritySettings struct {
	MaxAttempts       int
	LockMinutes       int
	CaptchaEnabled    bool
	CaptchaType       string
	PasswordMinLength int
}

// BilingualText carries a plugin-declared label in both source languages.
// Core config labels remain i18n message IDs and leave these fields empty.
type BilingualText struct {
	ZH string `json:"zh"`
	EN string `json:"en"`
}

// pluginSettingMeta is the declarative payload stored in sys_config.plugin_meta
// for plugin-owned tenant settings.
type pluginSettingMeta struct {
	Required   bool          `json:"required"`
	Min        *float64      `json:"min,omitempty"`
	Max        *float64      `json:"max,omitempty"`
	GroupLabel BilingualText `json:"groupLabel,omitempty"`
	Name       BilingualText `json:"name,omitempty"`
	Remark     BilingualText `json:"remark,omitempty"`
}

func parsePluginSettingMeta(raw json.RawMessage) pluginSettingMeta {
	var meta pluginSettingMeta
	if len(raw) == 0 || json.Unmarshal(raw, &meta) != nil {
		return meta
	}
	return meta
}

func mapConfigRow(id int64, group, key, name, valueType, value, defaultValue string, isSecret, isReadonly, tenantOverridable bool, effectMode, remark, ownerPlugin string, pluginMeta json.RawMessage, updatedAt time.Time) ConfigItem {
	meta := parsePluginSettingMeta(pluginMeta)
	return ConfigItem{
		ID: uint64(id), Group: group, Key: key, Name: name, ValueType: valueType,
		Value: value, DefaultValue: defaultValue, IsSecret: isSecret,
		IsReadonly: isReadonly, TenantOverridable: tenantOverridable,
		EffectMode: effectMode, Remark: remark, OwnerPlugin: ownerPlugin,
		Required: meta.Required, Min: meta.Min, Max: meta.Max,
		NameLabels: meta.Name, RemarkLabels: meta.Remark, GroupLabels: meta.GroupLabel,
		UpdatedAt: updatedAt,
	}
}

// LoginSecuritySettings reads the login policy, falling back to the built-in defaults when a key is missing or out of range.
func (r *AuthRepository) LoginSecuritySettings(ctx context.Context) (LoginSecuritySettings, error) {
	settings := LoginSecuritySettings{MaxAttempts: 5, LockMinutes: 30, CaptchaEnabled: false, CaptchaType: "slide", PasswordMinLength: 8}
	// security.captcha.type is a numeric enum: 0 = off, 1 = slide, 2 = click,
	// 3 = rotate. The style field is the single source of truth for both
	// "is a challenge required" and "which challenge to issue"; the legacy
	// security.captcha.enabled key has been retired.
	if kind, err := r.configIntValue(ctx, "security.captcha.type"); err != nil {
		return settings, err
	} else {
		switch kind {
		case 1:
			settings.CaptchaEnabled = true
			settings.CaptchaType = "slide"
		case 2:
			settings.CaptchaEnabled = true
			settings.CaptchaType = "click"
		case 3:
			settings.CaptchaEnabled = true
			settings.CaptchaType = "rotate"
		default:
			settings.CaptchaEnabled = false
			settings.CaptchaType = "slide"
		}
	}
	if value, err := r.configIntValue(ctx, "security.login.maxAttempts"); err != nil {
		return settings, err
	} else if value > 0 {
		settings.MaxAttempts = value
	}
	if value, err := r.configIntValue(ctx, "security.login.lockMinutes"); err != nil {
		return settings, err
	} else if value > 0 {
		settings.LockMinutes = value
	}
	if value, err := r.configIntValue(ctx, "security.password.minLength"); err != nil {
		return settings, err
	} else if value >= 8 && value <= 64 {
		settings.PasswordMinLength = value
	}
	return settings, nil
}

// NoticeRevokeWindowMinutes reads the post-publish revoke window in minutes for
// the request tenant (tenant override merged); 0 (including a missing key)
// means revoking is never time-limited.
func (r *AuthRepository) NoticeRevokeWindowMinutes(ctx context.Context) (int, error) {
	return r.effectiveConfigIntValue(ctx, "notice.revokeWindowMinutes")
}

func (r *AuthRepository) configIntValue(ctx context.Context, key string) (int, error) {
	value, err := r.queries.GetConfigValue(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, err
	}
	return parsed, nil
}

// ConfigValue reads one platform configuration value from sys_config.
// ErrNotFound means the key is not configured, which callers treat as "use the
// built-in default" rather than as a failure.
func (r *AuthRepository) ConfigValue(ctx context.Context, key string) (string, error) {
	value, err := r.queries.GetConfigValue(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(value), nil
}

// ListConfigs returns the configuration items of one group, or of every group when the group is empty.
func (r *AuthRepository) ListConfigs(ctx context.Context, group string) ([]ConfigItem, error) {
	group = strings.TrimSpace(group)
	var items []ConfigItem
	if group == "" {
		rows, err := r.queries.ListAllConfigs(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			item := mapConfigRow(row.ID, row.ConfigGroup, row.ConfigKey, row.Name, row.ValueType, row.ConfigValue, row.DefaultValue, row.IsSecret, row.IsReadonly, row.TenantOverridable, row.EffectMode, row.Remark, row.OwnerPlugin, row.PluginMeta, row.UpdatedAt)
			items = append(items, item)
		}
	} else {
		rows, err := r.queries.ListConfigsByGroup(ctx, group)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			item := mapConfigRow(row.ID, row.ConfigGroup, row.ConfigKey, row.Name, row.ValueType, row.ConfigValue, row.DefaultValue, row.IsSecret, row.IsReadonly, row.TenantOverridable, row.EffectMode, row.Remark, row.OwnerPlugin, row.PluginMeta, row.UpdatedAt)
			items = append(items, item)
		}
	}
	if items == nil {
		items = []ConfigItem{}
	}
	return items, nil
}

// ConfigMetadata loads one configuration item including its type and readonly flag, which the editor needs before it can validate a value.
func (r *AuthRepository) ConfigMetadata(ctx context.Context, key string) (ConfigItem, error) {
	row, err := r.queries.GetConfigByKey(ctx, key)
	if err != nil {
		return ConfigItem{}, err
	}
	return mapConfigRow(row.ID, row.ConfigGroup, row.ConfigKey, row.Name, row.ValueType, row.ConfigValue, row.DefaultValue, row.IsSecret, row.IsReadonly, row.TenantOverridable, row.EffectMode, row.Remark, row.OwnerPlugin, row.PluginMeta, row.UpdatedAt), nil
}

// UpdateConfig writes a platform value and records the before/after pair in the config log in one transaction. Secret values are masked in the log.
func (r *AuthRepository) UpdateConfig(ctx context.Context, key, value string, operatorID uint64) error {
	// Config changes are platform-scoped: the audit row in sys_config_log is
	// written with tenant_id=0. The core schema now protects sys_config_log
	// with FORCE ROW LEVEL SECURITY (tenant_id = app_current_tenant_id()), so
	// reusing the request transaction — which carries the caller's tenant and
	// has rls_bypass=false — would make that INSERT violate the policy.
	// Open a dedicated, bypassed transaction on our own handle instead, the
	// same way other platform-scoped writes in this package do. WithoutTx
	// prevents BeginTx from silently opening a savepoint on the request's
	// tenant transaction. The sys_config update itself is not tenant-filtered,
	// so running it here is safe.
	txCtx := ctxkey.WithRLSBypass(ctxkey.WithoutTx(ctx), true)
	tx, err := r.db.BeginTx(txCtx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	beforeRow, err := q.GetConfigByKeyForUpdate(txCtx, key)
	if err != nil {
		return err
	}
	before := mapConfigRow(beforeRow.ID, beforeRow.ConfigGroup, beforeRow.ConfigKey, beforeRow.Name, beforeRow.ValueType, beforeRow.ConfigValue, beforeRow.DefaultValue, beforeRow.IsSecret, beforeRow.IsReadonly, beforeRow.TenantOverridable, beforeRow.EffectMode, beforeRow.Remark, beforeRow.OwnerPlugin, beforeRow.PluginMeta, beforeRow.UpdatedAt)
	if before.IsReadonly {
		return ErrReadonly
	}
	if err := q.UpdateConfigValue(txCtx, sqlcstore.UpdateConfigValueParams{
		ConfigValue: value, ConfigKey: key, UpdatedBy: operatorID,
	}); err != nil {
		return err
	}
	beforeJSON, _ := json.Marshal(map[string]any{"value": auditConfigValue(before.Value, before.IsSecret)})
	afterJSON, _ := json.Marshal(map[string]any{"value": auditConfigValue(value, before.IsSecret)})
	if err := q.InsertConfigLog(txCtx, sqlcstore.InsertConfigLogParams{
		TenantID: 0, ConfigType: "config", ConfigKey: key, OperatorID: operatorID,
		BeforeJson: jsonNullRaw(beforeJSON), AfterJson: jsonNullRaw(afterJSON),
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// EffectiveConfigValue reads the value a request's tenant actually sees:
// COALESCE(sys_tenant_config override, sys_config platform value) for keys
// allowlisted by tenant_overridable, the platform value otherwise. Outside a
// request transaction (jobs-runner, bootstrap) there is no tenant on ctx, so it
// resolves to the platform value — sys_tenant_config rows are invisible under
// FORCE RLS without the app.tenant_id GUC. Callers that must read a specific
// tenant's override on a bypass connection use EffectiveConfigValueForTenant.
func (r *AuthRepository) EffectiveConfigValue(ctx context.Context, key string) (string, error) {
	return r.EffectiveConfigValueForTenant(ctx, key, requestTenantID(ctx))
}

// EffectiveConfigValueForTenant resolves one key for an explicit tenant id.
// A 0 tenant id means "no tenant context" and returns the platform value.
func (r *AuthRepository) EffectiveConfigValueForTenant(ctx context.Context, key string, tenantID uint64) (string, error) {
	value, err := r.queries.GetEffectiveConfigValue(ctx, sqlcstore.GetEffectiveConfigValueParams{
		ConfigKey: key, TenantID: tenantID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(value), nil
}

// effectiveConfigIntValue is configIntValue against the merged read path.
func (r *AuthRepository) effectiveConfigIntValue(ctx context.Context, key string) (int, error) {
	value, err := r.EffectiveConfigValue(ctx, key)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, err
	}
	return parsed, nil
}

// ListEffectiveConfigs returns every config with the request tenant's gated
// overrides merged into Value. It backs /api/system/configs/public so the
// frontend store sees tenant-effective values without knowing about overrides.
func (r *AuthRepository) ListEffectiveConfigs(ctx context.Context) ([]ConfigItem, error) {
	rows, err := r.queries.ListEffectiveConfigs(ctx, requestTenantID(ctx))
	if err != nil {
		return nil, err
	}
	items := make([]ConfigItem, 0, len(rows))
	for _, row := range rows {
		item := mapConfigRow(row.ID, row.ConfigGroup, row.ConfigKey, row.Name, row.ValueType, row.ConfigValue, row.DefaultValue, row.IsSecret, row.IsReadonly, row.TenantOverridable, row.EffectMode, row.Remark, row.OwnerPlugin, row.PluginMeta, row.UpdatedAt)
		if item.IsSecret && item.Value != "" {
			item.Value = "********"
		}
		items = append(items, item)
	}
	return items, nil
}

// ListTenantOverrides returns the config keys the current tenant may override,
// each with the platform value, the tenant's override (if any) and the
// effective value. Secret keys are masked in every value field.
func (r *AuthRepository) ListTenantOverrides(ctx context.Context) ([]TenantConfigItem, error) {
	rows, err := r.queries.ListTenantOverridableConfigs(ctx, requestTenantID(ctx))
	if err != nil {
		return nil, err
	}
	items := make([]TenantConfigItem, 0, len(rows))
	for _, row := range rows {
		meta := parsePluginSettingMeta(row.PluginMeta)
		item := TenantConfigItem{
			ID: uint64(row.ID), Group: row.ConfigGroup, Key: row.ConfigKey, Name: row.Name,
			ValueType: row.ValueType, PlatformValue: row.PlatformValue, DefaultValue: row.DefaultValue,
			IsSecret: row.IsSecret, IsReadonly: row.IsReadonly, EffectMode: row.EffectMode,
			Remark: row.Remark, OwnerPlugin: row.OwnerPlugin,
			Required: meta.Required, Min: meta.Min, Max: meta.Max,
			NameLabels: meta.Name, RemarkLabels: meta.Remark, GroupLabels: meta.GroupLabel,
			OverrideValue: row.OverrideValue.String, Overridden: row.Overridden,
			EffectiveValue: row.EffectiveValue, UpdatedAt: row.UpdatedAt,
		}
		if item.IsSecret {
			item.PlatformValue = auditConfigValue(item.PlatformValue, true)
			item.OverrideValue = auditConfigValue(item.OverrideValue, true)
			item.EffectiveValue = auditConfigValue(item.EffectiveValue, true)
		}
		items = append(items, item)
	}
	return items, nil
}

// UpsertTenantOverride stores one tenant override value. The catalogue row is
// locked first so the gate (tenant_overridable) and the secret/readonly guards
// are checked against the same row the write belongs to. The before entry in
// the log is the previous override, or the platform value when there was none.
func (r *AuthRepository) UpsertTenantOverride(ctx context.Context, key, value string, operatorID uint64) error {
	tenantID := requestTenantID(ctx)
	if tenantID == 0 {
		return ErrNotOverridable
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	catalog, err := q.GetConfigByKeyForUpdate(ctx, key)
	if err != nil {
		return err
	}
	if !catalog.TenantOverridable {
		return ErrNotOverridable
	}
	if catalog.IsSecret || catalog.IsReadonly {
		return ErrReadonly
	}
	beforeOverride, err := q.GetTenantConfigValue(ctx, sqlcstore.GetTenantConfigValueParams{
		TenantID: tenantID, ConfigKey: key,
	})
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	beforeValue := catalog.ConfigValue
	if err == nil {
		beforeValue = beforeOverride
	}
	if err := q.UpsertTenantConfig(ctx, sqlcstore.UpsertTenantConfigParams{
		TenantID: tenantID, ConfigGroup: catalog.ConfigGroup, ConfigKey: key,
		ConfigValue: value, UpdatedBy: operatorID,
	}); err != nil {
		return err
	}
	beforeJSON, _ := json.Marshal(map[string]any{"value": auditConfigValue(beforeValue, catalog.IsSecret)})
	afterJSON, _ := json.Marshal(map[string]any{"value": auditConfigValue(value, catalog.IsSecret)})
	if err := q.InsertConfigLog(ctx, sqlcstore.InsertConfigLogParams{
		TenantID: tenantID, ConfigType: "tenant_config", ConfigKey: key, OperatorID: operatorID,
		BeforeJson: jsonNullRaw(beforeJSON), AfterJson: jsonNullRaw(afterJSON),
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetTenantOverride deletes the current tenant's override so the key falls
// back to the platform value. ErrNotFound means no override existed.
func (r *AuthRepository) ResetTenantOverride(ctx context.Context, key string, operatorID uint64) error {
	tenantID := requestTenantID(ctx)
	if tenantID == 0 {
		return ErrNotOverridable
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	catalog, err := q.GetConfigByKeyForUpdate(ctx, key)
	if err != nil {
		return err
	}
	previous, err := q.GetTenantConfigValue(ctx, sqlcstore.GetTenantConfigValueParams{
		TenantID: tenantID, ConfigKey: key,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	affected, err := q.DeleteTenantConfig(ctx, sqlcstore.DeleteTenantConfigParams{
		TenantID: tenantID, ConfigKey: key,
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	beforeJSON, _ := json.Marshal(map[string]any{"value": auditConfigValue(previous, catalog.IsSecret)})
	afterJSON, _ := json.Marshal(map[string]any{"value": auditConfigValue(catalog.ConfigValue, catalog.IsSecret)})
	if err := q.InsertConfigLog(ctx, sqlcstore.InsertConfigLogParams{
		TenantID: tenantID, ConfigType: "tenant_config", ConfigKey: key, OperatorID: operatorID,
		BeforeJson: jsonNullRaw(beforeJSON), AfterJson: jsonNullRaw(afterJSON),
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func mapAuthProviderRow(id int64, userType, providerType, name, remark, clientID, secret, authURL, tokenURL, userInfoURL, agentID, callbackURL, scopes string, enabled bool, sort int32, updatedAt time.Time) AuthProvider {
	item := AuthProvider{
		ID: uint64(id), UserType: userType, ProviderType: providerType, Name: name, Remark: remark, ClientID: clientID,
		ClientSecret: secret, AuthorizationURL: authURL, TokenURL: tokenURL, UserInfoURL: userInfoURL,
		AgentID: agentID, CallbackURL: callbackURL, Scopes: scopes,
		Enabled: enabled, Sort: int(sort), UpdatedAt: updatedAt,
	}
	return item
}

// ListAuthProviders returns every third-party login provider with the client
// secret still encrypted. The HTTP layer decrypts it for the edit form (原文回显)
// before returning the list.
func (r *AuthRepository) ListAuthProviders(ctx context.Context) ([]AuthProvider, error) {
	rows, err := r.queries.ListAuthProviders(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]AuthProvider, 0, len(rows))
	for _, row := range rows {
		item := mapAuthProviderRow(row.ID, row.UserType, row.ProviderType, row.Name, row.Remark, row.ClientID, row.ClientSecretEncrypted,
			row.AuthorizationUrl, row.TokenUrl, row.UserInfoUrl, row.AgentID, row.CallbackUrl, row.Scopes,
			row.Enabled, row.Sort, row.UpdatedAt)
		items = append(items, item)
	}
	return items, nil
}

// AuthProviderSecret returns the encrypted client secret, which only the OAuth exchange needs.
func (r *AuthRepository) AuthProviderSecret(ctx context.Context, providerID uint64) (string, error) {
	return r.queries.GetAuthProviderSecret(ctx, int64(providerID))
}

// AuthProviderUserType returns the subject a provider serves ('admin'/'member').
func (r *AuthRepository) AuthProviderUserType(ctx context.Context, providerID uint64) (string, error) {
	return r.queries.GetAuthProviderUserType(ctx, int64(providerID))
}

// wrapAuthProviderDuplicate maps the partial unique index on enabled
// (user_type, provider_type) rows to a sentinel the API can explain.
func wrapAuthProviderDuplicate(err error) error {
	if ConstraintName(err) == "uk_social_provider_one_enabled" {
		return errors.Join(ErrAuthProviderDuplicateEnabled, err)
	}
	return err
}

// CreateAuthProvider inserts a third-party login provider.
func (r *AuthRepository) CreateAuthProvider(ctx context.Context, input SaveAuthProviderInput, operatorID uint64) (uint64, error) {
	id, err := r.queries.CreateAuthProvider(ctx, sqlcstore.CreateAuthProviderParams{
		UserType: input.UserType, ProviderType: input.ProviderType, Name: input.Name, Remark: input.Remark, ClientID: input.ClientID,
		ClientSecretEncrypted: input.ClientSecretEncrypted, AuthorizationUrl: input.AuthorizationURL,
		TokenUrl: input.TokenURL, UserInfoUrl: input.UserInfoURL, AgentID: input.AgentID,
		CallbackUrl: input.CallbackURL, Scopes: input.Scopes,
		Enabled: input.Enabled, Sort: int32(input.Sort),
		CreatedBy: operatorID,
	})
	return uint64(id), wrapAuthProviderDuplicate(err)
}

// UpdateAuthProvider rewrites a provider, including its encrypted client
// secret.
func (r *AuthRepository) UpdateAuthProvider(ctx context.Context, providerID uint64, input SaveAuthProviderInput, operatorID uint64) error {
	base := sqlcstore.UpdateAuthProviderParams{
		ProviderType: input.ProviderType, Name: input.Name, Remark: input.Remark, ClientID: input.ClientID,
		AuthorizationUrl: input.AuthorizationURL, TokenUrl: input.TokenURL, UserInfoUrl: input.UserInfoURL,
		AgentID: input.AgentID, CallbackUrl: input.CallbackURL, Scopes: input.Scopes,
		Enabled: input.Enabled, Sort: int32(input.Sort), ID: int64(providerID),
		UpdatedBy: operatorID,
	}
	affected, err := r.queries.UpdateAuthProviderWithSecret(ctx, sqlcstore.UpdateAuthProviderWithSecretParams{
		ProviderType: base.ProviderType, Name: base.Name, Remark: base.Remark, ClientID: base.ClientID,
		AuthorizationUrl: base.AuthorizationUrl, TokenUrl: base.TokenUrl, UserInfoUrl: base.UserInfoUrl,
		AgentID: base.AgentID, CallbackUrl: base.CallbackUrl, Scopes: base.Scopes,
		Enabled: base.Enabled, Sort: base.Sort, ClientSecretEncrypted: input.ClientSecretEncrypted, ID: base.ID,
		UpdatedBy: operatorID,
	})
	if err != nil {
		return wrapAuthProviderDuplicate(err)
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// SetAuthProviderCallbackURL stores the callback URL derived from the request
// origin after insert, when the operator left the field empty.
func (r *AuthRepository) SetAuthProviderCallbackURL(ctx context.Context, providerID uint64, callbackURL string, operatorID uint64) error {
	affected, err := r.queries.UpdateAuthProviderCallbackURL(ctx, sqlcstore.UpdateAuthProviderCallbackURLParams{
		CallbackUrl: callbackURL, ID: int64(providerID), UpdatedBy: operatorID,
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// UpdateAuthProviderStatus enables or disables a provider.
func (r *AuthRepository) UpdateAuthProviderStatus(ctx context.Context, providerID uint64, enabled bool) error {
	affected, err := r.queries.UpdateAuthProviderStatus(ctx, sqlcstore.UpdateAuthProviderStatusParams{
		Enabled: enabled, ID: int64(providerID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return wrapAuthProviderDuplicate(err)
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// DeleteAuthProvider soft deletes a provider that no user identity references.
func (r *AuthRepository) DeleteAuthProvider(ctx context.Context, providerID uint64) error {
	identities, err := r.queries.CountUserIdentitiesByProvider(ctx, providerID)
	if err != nil {
		return err
	}
	if identities > 0 {
		return ErrInUse
	}
	affected, err := r.queries.SoftDeleteAuthProvider(ctx, sqlcstore.SoftDeleteAuthProviderParams{
		ID: int64(providerID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

func mapStorageRow(id int64, name, storageType, endpoint, bucket, region, accessKey, secretKey, basePath, publicBaseURL string, useHTTPS, privateAccess bool, maxFileSize uint64, allowedExtensions string, isDefault, pathStyle bool, enabled bool, updatedAt time.Time) StorageConfig {
	return StorageConfig{
		ID: uint64(id), Name: name, StorageType: storageType, Endpoint: endpoint, Bucket: bucket, Region: region,
		AccessKey: accessKey, SecretKey: secretKey, BasePath: basePath, PublicBaseURL: publicBaseURL,
		UseHTTPS: useHTTPS, PrivateAccess: privateAccess, MaxFileSize: maxFileSize,
		AllowedExtensions: allowedExtensions, IsDefault: isDefault, PathStyle: pathStyle, Enabled: enabled, UpdatedAt: updatedAt,
	}
}

// ListStorageConfigs returns every storage backend with both keys still
// encrypted. The HTTP layer decrypts them for the edit form.
func (r *AuthRepository) ListStorageConfigs(ctx context.Context) ([]StorageConfig, error) {
	rows, err := r.queries.ListStorageConfigs(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]StorageConfig, 0, len(rows))
	for _, row := range rows {
		item := mapStorageRow(row.ID, row.Name, row.StorageType, row.Endpoint, row.Bucket, row.Region,
			row.AccessKeyEncrypted, row.SecretKeyEncrypted, row.BasePath, row.PublicBaseUrl,
			row.UseHttps, row.PrivateAccess, row.MaxFileSize, row.AllowedExtensions, row.IsDefault, row.PathStyle, row.Enabled, row.UpdatedAt)
		items = append(items, item)
	}
	return items, nil
}

// StorageSecrets returns the encrypted access key and secret of one backend.
func (r *AuthRepository) StorageSecrets(ctx context.Context, storageID uint64) (string, string, error) {
	row, err := r.queries.GetStorageSecrets(ctx, int64(storageID))
	return row.AccessKeyEncrypted.String, row.SecretKeyEncrypted.String, err
}

// StorageConfigByID loads one backend including its encrypted keys.
func (r *AuthRepository) StorageConfigByID(ctx context.Context, storageID uint64) (StorageConfig, error) {
	row, err := r.queries.GetStorageConfigByID(ctx, int64(storageID))
	if err != nil {
		return StorageConfig{}, err
	}
	return mapStorageRow(row.ID, row.Name, row.StorageType, row.Endpoint, row.Bucket, row.Region,
		row.AccessKeyEncrypted, row.SecretKeyEncrypted, row.BasePath, row.PublicBaseUrl,
		row.UseHttps, row.PrivateAccess, row.MaxFileSize, row.AllowedExtensions, row.IsDefault, row.PathStyle, row.Enabled, row.UpdatedAt), nil
}

// DefaultStorageConfig loads the backend new uploads go to.
func (r *AuthRepository) DefaultStorageConfig(ctx context.Context) (StorageConfig, error) {
	row, err := r.queries.GetDefaultStorageConfig(ctx)
	if err != nil {
		return StorageConfig{}, err
	}
	return mapStorageRow(row.ID, row.Name, row.StorageType, row.Endpoint, row.Bucket, row.Region,
		row.AccessKeyEncrypted, row.SecretKeyEncrypted, row.BasePath, row.PublicBaseUrl,
		row.UseHttps, row.PrivateAccess, row.MaxFileSize, row.AllowedExtensions, row.IsDefault, row.PathStyle, row.Enabled, row.UpdatedAt), nil
}

// CreateStorageConfig inserts a backend. Setting it as default clears the flag on every other backend in the same transaction, so at most one default can exist. The very first backend is promoted automatically so there is never a state without a default; a default backend must be enabled because GetDefaultStorageConfig filters enabled = TRUE.
func (r *AuthRepository) CreateStorageConfig(ctx context.Context, input SaveStorageConfigInput, operatorID uint64) (uint64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	_, err = q.GetDefaultStorageConfig(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if errors.Is(err, sql.ErrNoRows) && !input.IsDefault {
		// An empty (or broken) configuration set must regain a usable default
		// with the first row rather than leaving uploads without a target.
		input.IsDefault = true
	}
	if input.IsDefault && !input.Enabled {
		return 0, ErrCannotDisableDefault
	}
	if input.IsDefault {
		if err := q.ClearDefaultStorageConfigs(ctx); err != nil {
			return 0, err
		}
	}
	id, err := q.CreateStorageConfig(ctx, sqlcstore.CreateStorageConfigParams{
		Name: input.Name, StorageType: input.StorageType, Endpoint: input.Endpoint, Bucket: input.Bucket,
		Region: input.Region, AccessKeyEncrypted: optionalString(input.AccessKeyEncrypted),
		SecretKeyEncrypted: optionalString(input.SecretKeyEncrypted), BasePath: input.BasePath,
		PublicBaseUrl: input.PublicBaseURL, UseHttps: input.UseHTTPS,
		PrivateAccess: input.PrivateAccess, MaxFileSize: input.MaxFileSize,
		AllowedExtensions: optionalString(input.AllowedExtensions), IsDefault: input.IsDefault,
		PathStyle: input.PathStyle, Enabled: input.Enabled, CreatedBy: operatorID,
	})
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return uint64(id), nil
}

// UpdateStorageConfig rewrites a backend, including both encrypted keys. Empty
// keys are encrypted and stored as real values. Promoting to default demotes
// the previous backend in the same transaction.
func (r *AuthRepository) UpdateStorageConfig(ctx context.Context, storageID uint64, input SaveStorageConfigInput, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetStorageConfigByID(ctx, int64(storageID))
	if err != nil {
		return err
	}
	if current.IsDefault && !input.IsDefault {
		// Demoting the only default leaves no storage for new uploads. Promote a
		// replacement explicitly through SetDefaultStorageConfig instead.
		return ErrStorageDefaultUnset
	}
	if !input.Enabled && (current.IsDefault || input.IsDefault) {
		// Promoting a disabled backend to default in the same request must not
		// slip past the guard: GetDefaultStorage only accepts enabled = TRUE, so the
		// tenant would lose its upload target.
		return ErrCannotDisableDefault
	}
	checks, err := r.storageDeleteChecksTx(ctx, tx, q, storageID)
	if err != nil {
		return err
	}
	if checks.FileCount > 0 && storageLocationChanged(current, input) {
		// Files keep the id of the backend they were uploaded to. Moving that
		// backend would make every historical object unreachable.
		return ErrStorageLocationImmutable
	}
	if input.IsDefault {
		if err := q.ClearOtherDefaultStorageConfigs(ctx, int64(storageID)); err != nil {
			return err
		}
	}
	affected, err := q.UpdateStorageConfigWithBothKeys(ctx, sqlcstore.UpdateStorageConfigWithBothKeysParams{
		Name: input.Name, StorageType: input.StorageType, Endpoint: input.Endpoint, Bucket: input.Bucket,
		Region: input.Region, BasePath: input.BasePath, PublicBaseUrl: input.PublicBaseURL,
		UseHttps: input.UseHTTPS, PrivateAccess: input.PrivateAccess, MaxFileSize: input.MaxFileSize,
		AllowedExtensions: optionalString(input.AllowedExtensions), IsDefault: input.IsDefault,
		PathStyle: input.PathStyle, Enabled: input.Enabled,
		AccessKeyEncrypted: optionalString(input.AccessKeyEncrypted),
		SecretKeyEncrypted: optionalString(input.SecretKeyEncrypted), ID: int64(storageID),
		UpdatedBy: operatorID,
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

// UpdateStorageConfigStatus toggles a backend without rewriting its settings.
// The default backend cannot be disabled: GetDefaultStorage only accepts
// enabled = TRUE, so doing so would leave uploads without a target.
func (r *AuthRepository) UpdateStorageConfigStatus(ctx context.Context, storageID uint64, enabled bool, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetStorageConfigByID(ctx, int64(storageID))
	if err != nil {
		return err
	}
	if !enabled && current.IsDefault {
		return ErrCannotDisableDefault
	}
	affected, err := q.UpdateStorageConfigStatus(ctx, sqlcstore.UpdateStorageConfigStatusParams{
		ID: int64(storageID), Enabled: enabled, UpdatedBy: operatorID,
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

// SetDefaultStorageConfig promotes an enabled backend to default and demotes
// the previous one. A disabled backend is refused because uploads and the
// public file download path both require enabled = TRUE.
func (r *AuthRepository) SetDefaultStorageConfig(ctx context.Context, storageID uint64, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetStorageConfigByID(ctx, int64(storageID))
	if err != nil {
		return err
	}
	if !current.Enabled {
		return ErrDefaultStorageDisabled
	}
	if !current.IsDefault {
		if err := q.ClearOtherDefaultStorageConfigs(ctx, int64(storageID)); err != nil {
			return err
		}
		affected, err := q.SetStorageConfigDefault(ctx, sqlcstore.SetStorageConfigDefaultParams{
			ID: int64(storageID), UpdatedBy: operatorID,
		})
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrNotFound
		}
	}
	return tx.Commit()
}

// storageLocationChanged reports whether the edit would move objects already
// stored under this backend. Name, size limits, allowed extensions and keys may
// change without invalidating object keys; the location/access fields may not.
func storageLocationChanged(current sqlcstore.GetStorageConfigByIDRow, input SaveStorageConfigInput) bool {
	return current.StorageType != input.StorageType ||
		current.Endpoint != input.Endpoint ||
		current.Bucket != input.Bucket ||
		current.Region != input.Region ||
		current.BasePath != input.BasePath ||
		current.PublicBaseUrl != input.PublicBaseURL ||
		current.UseHttps != input.UseHTTPS ||
		current.PrivateAccess != input.PrivateAccess ||
		current.PathStyle != input.PathStyle
}

// storageDeleteChecksTx loads the default flag and the number of live files
// bound to a backend. sys_file is tenant-scoped while storage configs are
// global, so the count temporarily bypasses RLS inside the caller's transaction.
func (r *AuthRepository) storageDeleteChecksTx(ctx context.Context, tx *Tx, q *sqlcstore.Queries, storageID uint64) (sqlcstore.GetStorageDeleteChecksRow, error) {
	if _, err := tx.ExecContext(ctx, sqlQuery("DeleteStorageConfigSelect")); err != nil {
		return sqlcstore.GetStorageDeleteChecksRow{}, err
	}
	checks, err := q.GetStorageDeleteChecks(ctx, int64(storageID))
	if err != nil {
		return sqlcstore.GetStorageDeleteChecksRow{}, err
	}
	if _, err := tx.ExecContext(ctx, sqlQuery("DeleteStorageConfigSelect2")); err != nil {
		return sqlcstore.GetStorageDeleteChecksRow{}, err
	}
	return checks, nil
}

// DeleteStorageConfig soft deletes a backend. The default backend and any backend still holding
// files (across all tenants) are refused with ErrDefaultOrInUse.
func (r *AuthRepository) DeleteStorageConfig(ctx context.Context, storageID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	checks, err := r.storageDeleteChecksTx(ctx, tx, q, storageID)
	if err != nil {
		return err
	}
	if checks.IsDefault || checks.FileCount > 0 {
		return ErrDefaultOrInUse
	}
	affected, err := q.SoftDeleteStorageConfig(ctx, sqlcstore.SoftDeleteStorageConfigParams{
		ID: int64(storageID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, sqlQuery("DeleteStorageConfigSelect2")); err != nil {
		return err
	}
	return tx.Commit()
}

// mailConfigRow mirrors the generated mail-config row structs, which sqlc
// emits once per query with identical fields. The conversions below rely on
// Go's structural conversion between identical struct types.
type mailConfigRow struct {
	ID                int64
	Name              string
	SmtpHost          string
	SmtpPort          int32
	Encryption        string
	Username          string
	PasswordEncrypted string
	SenderName        string
	SenderEmail       string
	IsDefault         bool
	Enabled           bool
	UpdatedAt         time.Time
}

func mapMailRow(row mailConfigRow) MailConfig {
	return MailConfig{
		ID: uint64(row.ID), Name: row.Name, SmtpHost: row.SmtpHost,
		SmtpPort: int(row.SmtpPort), Encryption: row.Encryption, Username: row.Username,
		Password: row.PasswordEncrypted, SenderName: row.SenderName,
		SenderEmail: row.SenderEmail,
		IsDefault:   row.IsDefault, Enabled: row.Enabled, UpdatedAt: row.UpdatedAt,
	}
}

// ListMailConfigs returns every SMTP account with its password still encrypted.
// The HTTP layer decrypts it for the edit form; masking here would leave the
// handler decrypting "********" and send an empty password back to the UI.
func (r *AuthRepository) ListMailConfigs(ctx context.Context) ([]MailConfig, error) {
	rows, err := r.queries.ListMailConfigs(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]MailConfig, 0, len(rows))
	for _, row := range rows {
		items = append(items, mapMailRow(mailConfigRow(row)))
	}
	return items, nil
}

// MailConfigByID loads one account including ciphertext; only the test-send
// handler and the update path need the real secret.
func (r *AuthRepository) MailConfigByID(ctx context.Context, id uint64) (MailConfig, error) {
	row, err := r.queries.GetMailConfigByID(ctx, int64(id))
	if err != nil {
		return MailConfig{}, err
	}
	return mapMailRow(mailConfigRow(row)), nil
}

// DefaultMailConfig loads the account used by invitations and every other
// system mail. A disabled or absent default is reported as sql.ErrNoRows,
// which ConfigMailer converts to mailer.ErrUnconfigured.
func (r *AuthRepository) DefaultMailConfig(ctx context.Context) (MailConfig, error) {
	row, err := r.queries.GetDefaultMailConfig(ctx)
	if err != nil {
		return MailConfig{}, err
	}
	return mapMailRow(mailConfigRow(row)), nil
}

// CreateMailConfig inserts one SMTP account. Promoting it to default clears
// the previous flag in the same transaction; a default must be enabled so
// there is always a usable sender afterwards.
func (r *AuthRepository) CreateMailConfig(ctx context.Context, input SaveMailConfigInput, operatorID uint64) (uint64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if input.IsDefault && !input.Enabled {
		return 0, ErrDefaultMailDisabled
	}
	if input.IsDefault {
		if err := q.ClearDefaultMailConfigs(ctx); err != nil {
			return 0, err
		}
	}
	id, err := q.CreateMailConfig(ctx, sqlcstore.CreateMailConfigParams{
		Name: input.Name, SmtpHost: input.SmtpHost, SmtpPort: int32(input.SmtpPort),
		Encryption: input.Encryption, Username: input.Username,
		PasswordEncrypted: input.PasswordEncrypted, SenderName: input.SenderName,
		SenderEmail: input.SenderEmail,
		IsDefault:   input.IsDefault, Enabled: input.Enabled, CreatedBy: operatorID,
	})
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return uint64(id), nil
}

// UpdateMailConfig rewrites one account, including its encrypted password.
// An empty password is encrypted and stored as a real value. Promoting a row
// to default demotes the previous one in the same transaction.
func (r *AuthRepository) UpdateMailConfig(ctx context.Context, id uint64, input SaveMailConfigInput, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetMailConfigByID(ctx, int64(id))
	if err != nil {
		return err
	}
	if !input.Enabled && (current.IsDefault || input.IsDefault) {
		return ErrDefaultMailConfig
	}
	if input.IsDefault {
		if err := q.ClearOtherDefaultMailConfigs(ctx, int64(id)); err != nil {
			return err
		}
	}
	affected, err := q.UpdateMailConfigWithPassword(ctx, sqlcstore.UpdateMailConfigWithPasswordParams{
		Name: input.Name, SmtpHost: input.SmtpHost, SmtpPort: int32(input.SmtpPort),
		Encryption: input.Encryption, Username: input.Username,
		PasswordEncrypted: input.PasswordEncrypted, SenderName: input.SenderName,
		SenderEmail: input.SenderEmail,
		IsDefault:   input.IsDefault, Enabled: input.Enabled, UpdatedBy: operatorID, ID: int64(id),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

// UpdateMailConfigStatus toggles one account. The default cannot be disabled
// because there would be no sender for invitations.
func (r *AuthRepository) UpdateMailConfigStatus(ctx context.Context, id uint64, enabled bool, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetMailConfigByID(ctx, int64(id))
	if err != nil {
		return err
	}
	if !enabled && current.IsDefault {
		return ErrDefaultMailConfig
	}
	affected, err := q.UpdateMailConfigStatus(ctx, sqlcstore.UpdateMailConfigStatusParams{
		ID: int64(id), Enabled: enabled, UpdatedBy: operatorID,
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

// SetDefaultMailConfig promotes an enabled account and demotes the previous
// default. A disabled account is refused: DefaultMailConfig only sees enabled.
func (r *AuthRepository) SetDefaultMailConfig(ctx context.Context, id uint64, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetMailConfigByID(ctx, int64(id))
	if err != nil {
		return err
	}
	if !current.Enabled {
		return ErrDefaultMailDisabled
	}
	if !current.IsDefault {
		if err := q.ClearOtherDefaultMailConfigs(ctx, int64(id)); err != nil {
			return err
		}
		affected, err := q.SetMailConfigDefault(ctx, sqlcstore.SetMailConfigDefaultParams{
			ID: int64(id), UpdatedBy: operatorID,
		})
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrNotFound
		}
	}
	return tx.Commit()
}

// UnsetDefaultMailConfig demotes the current default, leaving the deployment
// with zero defaults. That is a valid state: mail-only features report
// "unconfigured" until another account is promoted. Unsetting a row that is
// already not the default is a no-op.
func (r *AuthRepository) UnsetDefaultMailConfig(ctx context.Context, id uint64, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	affected, err := q.UnsetMailConfigDefault(ctx, sqlcstore.UnsetMailConfigDefaultParams{
		ID: int64(id), UpdatedBy: operatorID,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		// Distinguish "already demoted" from "row does not exist".
		if _, err := q.GetMailConfigByID(ctx, int64(id)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteMailConfig soft deletes an account. The default is protected for the
// same reason it cannot be disabled.
func (r *AuthRepository) DeleteMailConfig(ctx context.Context, id uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetMailConfigByID(ctx, int64(id))
	if err != nil {
		return err
	}
	if current.IsDefault {
		return ErrDefaultMailConfig
	}
	affected, err := q.SoftDeleteMailConfig(ctx, sqlcstore.SoftDeleteMailConfigParams{
		ID: int64(id), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

// smsConfigRow mirrors the generated SMS row structs (identical field sets),
// so each generated query row converts structurally to this common shape.
type smsConfigRow struct {
	ID                 int64
	Name               string
	Provider           string
	AccessKeyEncrypted string
	SecretKeyEncrypted string
	SignName           string
	TemplateID         string
	AppID              string
	Region             string
	Endpoint           string
	IsDefault          bool
	Enabled            bool
	UpdatedAt          time.Time
}

func mapSmsRow(row smsConfigRow) SmsConfig {
	return SmsConfig{
		ID: uint64(row.ID), Name: row.Name, Provider: row.Provider,
		AccessKey: row.AccessKeyEncrypted, SecretKey: row.SecretKeyEncrypted,
		SignName: row.SignName, TemplateID: row.TemplateID, AppID: row.AppID,
		Region: row.Region, Endpoint: row.Endpoint,
		IsDefault: row.IsDefault, Enabled: row.Enabled, UpdatedAt: row.UpdatedAt,
	}
}

// ListSmsConfigs returns every gateway with its keys still encrypted. The HTTP
// layer decrypts them for the edit form; masking here would round-trip blanks.
func (r *AuthRepository) ListSmsConfigs(ctx context.Context) ([]SmsConfig, error) {
	rows, err := r.queries.ListSmsConfigs(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]SmsConfig, 0, len(rows))
	for _, row := range rows {
		items = append(items, mapSmsRow(smsConfigRow(row)))
	}
	return items, nil
}

// SmsConfigByID loads one gateway including ciphertext (update handler).
func (r *AuthRepository) SmsConfigByID(ctx context.Context, id uint64) (SmsConfig, error) {
	row, err := r.queries.GetSmsConfigByID(ctx, int64(id))
	if err != nil {
		return SmsConfig{}, err
	}
	return mapSmsRow(smsConfigRow(row)), nil
}

// DefaultSmsConfig loads the enabled default gateway used for sending.
func (r *AuthRepository) DefaultSmsConfig(ctx context.Context) (SmsConfig, error) {
	row, err := r.queries.GetDefaultSmsConfig(ctx)
	if err != nil {
		return SmsConfig{}, err
	}
	return mapSmsRow(smsConfigRow(row)), nil
}

// CreateSmsConfig inserts one gateway. Promoting it to default clears the old
// flag in the same transaction; a default must stay enabled.
func (r *AuthRepository) CreateSmsConfig(ctx context.Context, input SaveSmsConfigInput, operatorID uint64) (uint64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if input.IsDefault && !input.Enabled {
		return 0, ErrDefaultSmsDisabled
	}
	if input.IsDefault {
		if err := q.ClearDefaultSmsConfigs(ctx); err != nil {
			return 0, err
		}
	}
	id, err := q.CreateSmsConfig(ctx, sqlcstore.CreateSmsConfigParams{
		Name: input.Name, Provider: input.Provider,
		AccessKeyEncrypted: input.AccessKeyEncrypted,
		SecretKeyEncrypted: input.SecretKeyEncrypted,
		SignName:           input.SignName, TemplateID: input.TemplateID,
		AppID:  input.AppID,
		Region: input.Region, Endpoint: input.Endpoint,
		IsDefault: input.IsDefault, Enabled: input.Enabled, CreatedBy: operatorID,
	})
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return uint64(id), nil
}

// UpdateSmsConfig rewrites one gateway, including encrypted keys. An empty
// key is encrypted and stored as a real value, clearing the stored secret.
func (r *AuthRepository) UpdateSmsConfig(ctx context.Context, id uint64, input SaveSmsConfigInput, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetSmsConfigByID(ctx, int64(id))
	if err != nil {
		return err
	}
	if !input.Enabled && (current.IsDefault || input.IsDefault) {
		return ErrDefaultSmsConfig
	}
	if input.IsDefault {
		if err := q.ClearOtherDefaultSmsConfigs(ctx, int64(id)); err != nil {
			return err
		}
	}
	affected, err := q.UpdateSmsConfigWithSecrets(ctx, sqlcstore.UpdateSmsConfigWithSecretsParams{
		Name: input.Name, Provider: input.Provider,
		AccessKeyEncrypted: input.AccessKeyEncrypted,
		SecretKeyEncrypted: input.SecretKeyEncrypted,
		SignName:           input.SignName, TemplateID: input.TemplateID,
		AppID:  input.AppID,
		Region: input.Region, Endpoint: input.Endpoint,
		IsDefault: input.IsDefault, Enabled: input.Enabled,
		UpdatedBy: operatorID, ID: int64(id),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

// UpdateSmsConfigStatus toggles one gateway. The default cannot be disabled.
func (r *AuthRepository) UpdateSmsConfigStatus(ctx context.Context, id uint64, enabled bool, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetSmsConfigByID(ctx, int64(id))
	if err != nil {
		return err
	}
	if !enabled && current.IsDefault {
		return ErrDefaultSmsConfig
	}
	affected, err := q.UpdateSmsConfigStatus(ctx, sqlcstore.UpdateSmsConfigStatusParams{
		ID: int64(id), Enabled: enabled, UpdatedBy: operatorID,
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

// SetDefaultSmsConfig promotes an enabled gateway and demotes the old default.
func (r *AuthRepository) SetDefaultSmsConfig(ctx context.Context, id uint64, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetSmsConfigByID(ctx, int64(id))
	if err != nil {
		return err
	}
	if !current.Enabled {
		return ErrDefaultSmsDisabled
	}
	if !current.IsDefault {
		if err := q.ClearOtherDefaultSmsConfigs(ctx, int64(id)); err != nil {
			return err
		}
		affected, err := q.SetSmsConfigDefault(ctx, sqlcstore.SetSmsConfigDefaultParams{
			ID: int64(id), UpdatedBy: operatorID,
		})
		if err != nil {
			return err
		}
		if affected != 1 {
			return ErrNotFound
		}
	}
	return tx.Commit()
}

// UnsetDefaultSmsConfig demotes the default, leaving zero defaults (valid).
func (r *AuthRepository) UnsetDefaultSmsConfig(ctx context.Context, id uint64, operatorID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	affected, err := q.UnsetSmsConfigDefault(ctx, sqlcstore.UnsetSmsConfigDefaultParams{
		ID: int64(id), UpdatedBy: operatorID,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		if _, err := q.GetSmsConfigByID(ctx, int64(id)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteSmsConfig soft-deletes a gateway; the default is protected.
func (r *AuthRepository) DeleteSmsConfig(ctx context.Context, id uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	current, err := q.GetSmsConfigByID(ctx, int64(id))
	if err != nil {
		return err
	}
	if current.IsDefault {
		return ErrDefaultSmsConfig
	}
	affected, err := q.SoftDeleteSmsConfig(ctx, sqlcstore.SoftDeleteSmsConfigParams{
		ID: int64(id), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

func auditConfigValue(value string, secret bool) string {
	if secret && value != "" {
		return "********"
	}
	return value
}
