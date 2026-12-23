package store

import (
	"context"
	"database/sql"
	"time"

	"dragz-admin/backend/internal/menuperm"
)

// AuthStore is the persistence boundary used by logic/httpapi for auth/session flows.
// PostgreSQL is implemented by AuthRepository; other drivers should provide their own impl.
type AuthStore interface {
	CountUsers() (int64, error)
	FindUserByUsername(ctx context.Context, username string) (User, error)
	FindUserByID(ctx context.Context, userID uint64) (User, error)
	LoginSecuritySettings(ctx context.Context) (LoginSecuritySettings, error)
	RecordLoginFailure(ctx context.Context, tenantID uint64, username, ip, userAgent, reason string, lockUntil *time.Time) error
	RecordLoginSuccess(ctx context.Context, userID, tenantID uint64, username, ip, userAgent string) error
	ClearLoginFailures(ctx context.Context, userID uint64) error
	SaveRefreshToken(ctx context.Context, userID, tenantID uint64, tokenHash, familyID, deviceID, deviceName, ip, userAgent string, expiresAt time.Time) (uint64, error)
	FindRefreshSession(ctx context.Context, tokenHash string) (RefreshSession, error)
	FindRefreshSessionByID(ctx context.Context, sessionID uint64) (RefreshSession, error)
	ForceLogoutUser(ctx context.Context, userID uint64) error
	UserRoleIDs(ctx context.Context, userID, tenantID uint64) ([]uint64, error)
	UserRoles(ctx context.Context, userID uint64) ([]UserRole, error)
	UserPositions(ctx context.Context, userID uint64) ([]PositionRef, error)
	PositionRefsByIDs(ctx context.Context, ids []uint64) (map[uint64]PositionRef, error)
	DepartmentRef(ctx context.Context, departmentID sql.NullInt64) (NamedRef, error)
	PermissionCodes(ctx context.Context, userID uint64, superAdmin bool) ([]string, error)
	Menus(ctx context.Context, userID uint64, superAdmin bool) ([]Menu, error)
	ResolveUserDataScope(ctx context.Context, userID uint64) (DataScope, error)
}

// UserStore covers admin user CRUD (beyond AuthStore lookups).
type UserStore interface {
	ListUsers(ctx context.Context, filter UserListFilter) ([]UserListItem, int64, error)
	UserDetail(ctx context.Context, userID uint64) (UserDetail, error)
	CreateUser(ctx context.Context, input SaveUserInput) (uint64, error)
	UpdateUser(ctx context.Context, userID uint64, input SaveUserInput) error
	DeleteUser(ctx context.Context, userID uint64) error
	ResetUserPassword(ctx context.Context, userID uint64, passwordHash string, mustChangePassword bool) error
	UpdateSelfProfile(ctx context.Context, userID uint64, input SelfProfileInput) error
	UpdateSelfEmail(ctx context.Context, userID uint64, email string) error
	UpdateSelfMobile(ctx context.Context, userID uint64, mobile string) error
	ChangeSelfPassword(ctx context.Context, userID uint64, oldHash, passwordHash string) error
}

// JobStore covers scheduled jobs and job logs.
type JobStore interface {
	ListJobs(ctx context.Context) ([]ScheduledJob, error)
	JobByID(ctx context.Context, jobID uint64) (ScheduledJob, error)
	CreateJob(ctx context.Context, input SaveJobInput) (uint64, error)
	UpdateJob(ctx context.Context, jobID uint64, input SaveJobInput) error
	DeleteJob(ctx context.Context, jobID uint64) error
	ListEnabledJobs(ctx context.Context) ([]ScheduledJob, error)
	UpdateJobNextRunAt(ctx context.Context, jobID uint64, next time.Time) error
	StartJobLog(ctx context.Context, jobID uint64, triggerType string, attempt int) (uint64, error)
	FinishJobLog(ctx context.Context, jobID, logID uint64, success bool, output, errorMessage string) error
	ListJobLogs(ctx context.Context, jobID uint64, filter JobLogFilter, page, pageSize int) ([]JobLog, int64, error)
}

// SettingsStore covers system config, auth providers, and storage configs.
type SettingsStore interface {
	ListConfigs(ctx context.Context, group string) ([]ConfigItem, error)
	ConfigMetadata(ctx context.Context, key string) (ConfigItem, error)
	UpdateConfig(ctx context.Context, key, value string, operatorID uint64) error
	ListAuthProviders(ctx context.Context) ([]AuthProvider, error)
	CreateAuthProvider(ctx context.Context, input SaveAuthProviderInput, operatorID uint64) (uint64, error)
	UpdateAuthProvider(ctx context.Context, providerID uint64, input SaveAuthProviderInput, operatorID uint64) error
	SetAuthProviderCallbackURL(ctx context.Context, providerID uint64, callbackURL string, operatorID uint64) error
	DeleteAuthProvider(ctx context.Context, providerID uint64) error
	ListStorageConfigs(ctx context.Context) ([]StorageConfig, error)
	DefaultStorageConfig(ctx context.Context) (StorageConfig, error)
	CreateStorageConfig(ctx context.Context, input SaveStorageConfigInput, operatorID uint64) (uint64, error)
	UpdateStorageConfig(ctx context.Context, storageID uint64, input SaveStorageConfigInput, operatorID uint64) error
	DeleteStorageConfig(ctx context.Context, storageID uint64) error
	ListMailConfigs(ctx context.Context) ([]MailConfig, error)
	MailConfigByID(ctx context.Context, id uint64) (MailConfig, error)
	DefaultMailConfig(ctx context.Context) (MailConfig, error)
	CreateMailConfig(ctx context.Context, input SaveMailConfigInput, operatorID uint64) (uint64, error)
	UpdateMailConfig(ctx context.Context, id uint64, input SaveMailConfigInput, operatorID uint64) error
	UpdateMailConfigStatus(ctx context.Context, id uint64, enabled bool, operatorID uint64) error
	SetDefaultMailConfig(ctx context.Context, id uint64, operatorID uint64) error
	UnsetDefaultMailConfig(ctx context.Context, id uint64, operatorID uint64) error
	DeleteMailConfig(ctx context.Context, id uint64) error
	ListSmsConfigs(ctx context.Context) ([]SmsConfig, error)
	SmsConfigByID(ctx context.Context, id uint64) (SmsConfig, error)
	DefaultSmsConfig(ctx context.Context) (SmsConfig, error)
	CreateSmsConfig(ctx context.Context, input SaveSmsConfigInput, operatorID uint64) (uint64, error)
	UpdateSmsConfig(ctx context.Context, id uint64, input SaveSmsConfigInput, operatorID uint64) error
	UpdateSmsConfigStatus(ctx context.Context, id uint64, enabled bool, operatorID uint64) error
	SetDefaultSmsConfig(ctx context.Context, id uint64, operatorID uint64) error
	UnsetDefaultSmsConfig(ctx context.Context, id uint64, operatorID uint64) error
	DeleteSmsConfig(ctx context.Context, id uint64) error
}

// PluginStore covers the plugin catalog, its runtime state and the
// bookkeeping for plugin migrations.
type PluginStore interface {
	Bootstrap(ctx context.Context) error
	Seed(ctx context.Context) error
	SyncCatalog(ctx context.Context, entries []PluginCatalogEntry) error
	// SyncAuditCatalog aligns sys_audit_catalog with the core + compiled plugin
	// operation-log contributions so the database CHECK matches Go validation.
	SyncAuditCatalog(ctx context.Context, entries []AuditCatalogEntry) error
	// SyncTenantSettings aligns plugin-owned sys_config rows with the active
	// plugin declarations and removes stale keys/overrides for those plugins.
	SyncTenantSettings(ctx context.Context, plugins []string, entries []TenantSettingEntry) error
	ListPlugins(ctx context.Context) ([]PluginRecord, error)
	SetPluginEnabled(ctx context.Context, pluginID string, enabled bool) (bool, error)
	// MarkPluginInstalled records that Install finished without enabling.
	MarkPluginInstalled(ctx context.Context, pluginID string) (bool, error)
	SetPluginError(ctx context.Context, pluginID, message string) error
	AppliedMigrations(ctx context.Context, pluginID string) (map[string]string, error)
	// AppliedMigrationsAll returns every plugin's applied versions in one
	// query (AUDIT PLUGIN-CACHE-001) so the plugin-center list does not issue
	// one query per plugin.
	AppliedMigrationsAll(ctx context.Context) (map[string]map[string]bool, error)
	ApplyMigration(ctx context.Context, pluginID, version, name, checksum, script string) error
	AcquireMigrationLock(ctx context.Context, timeout time.Duration) (func(), error)
	// UninstallPlugin removes a plugin's tables (dropTables), its menu rows and
	// role grants, its migration bookkeeping and its catalog row, in one
	// transaction. Table names must be plain identifiers; anything else is
	// rejected before DDL runs.
	UninstallPlugin(ctx context.Context, pluginID string, dropTables []string) error
	// MenuCodeIndex and SyncPermissionMenus keep sys_menu buttons aligned with
	// the compiled route table.
	MenuCodeIndex(ctx context.Context) (map[string]uint64, error)
	SyncPermissionMenus(ctx context.Context, buttons []menuperm.Button) error
	// SyncPluginMenus upserts the menus declared in plugin.Meta.Menus and
	// retires the ones a plugin stopped declaring. Ids are allocated by the
	// sequence, never written by a plugin.
	SyncPluginMenus(ctx context.Context, pluginIDs []string, nodes []menuperm.MenuNode) error
}

// Ensure AuthRepository satisfies the expanded store interfaces.
var (
	_ AuthStore     = (*AuthRepository)(nil)
	_ UserStore     = (*AuthRepository)(nil)
	_ JobStore      = (*AuthRepository)(nil)
	_ SettingsStore = (*AuthRepository)(nil)
	_ PluginStore   = (*PluginRepository)(nil)
)
