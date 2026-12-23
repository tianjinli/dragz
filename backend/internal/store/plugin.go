package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/lib/pq"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// migrationLockKey is the pg_advisory_lock key that serialises every schema
// mutation (bootstrap, seed, catalog sync, startup migrations, enable and
// disable) across processes. The hex spells "dragzplg".
const migrationLockKey int64 = 0x647261677A706C67

// maxLastErrorLen keeps a runaway SQL error from filling the column.
const maxLastErrorLen = 1000

// pluginIDPattern mirrors plugin.ValidID. It is duplicated instead of imported
// because store must not depend on internal/plugin (store → plugin → app →
// store). Only UninstallPlugin uses it, and only to refuse an identifier it is
// about to put in a DDL statement.
var pluginIDPattern = regexp.MustCompile(`^[a-z][a-z0-9]{2,15}$`)

// tableNamePattern is the only shape UninstallPlugin will interpolate into
// DROP TABLE. It excludes schema qualification, quoting and anything else that
// could turn a declared table name into a different statement.
var tableNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// PluginCatalogEntry is the neutral projection of a plugin declaration that
// the store accepts. It exists so this package does not import
// internal/plugin, which would create a cycle
// (store → plugin → app → store).
type PluginCatalogEntry struct {
	ID          string
	Name        string
	Version     string
	Description string
	Builtin     bool
}

// AuditCatalogEntry is one row of sys_audit_catalog, the DB-side counterpart
// of auditlog.Entry. OwnerPlugin is empty for core codes and the declaring
// plugin ID for plugin-contributed codes.
type AuditCatalogEntry struct {
	Kind        string // "module" or "action"
	Code        string
	LabelZH     string
	LabelEN     string
	OwnerPlugin string
}

// TenantSettingEntry is one declarative sys_config row owned by a plugin.
// Bilingual labels travel in plugin_meta; Name/Remark/Group columns keep the
// source-language text for core compatibility.
type TenantSettingEntry struct {
	OwnerPlugin  string
	Key          string
	Group        string
	Name         BilingualText
	Remark       BilingualText
	ValueType    string
	DefaultValue string
	Required     bool
	Min          *float64
	Max          *float64
	GroupLabel   BilingualText
}

// PluginRecord is the persisted state of one plugin.
type PluginRecord struct {
	ID          string
	Name        string
	Version     string
	Description string
	Builtin     bool
	Enabled     bool
	LastError   string
	EnabledAt   time.Time
	// InstalledAt is set by Install (and by Enable for the enable-without-prior-install path).
	// It is cleared when the catalog row is deleted on Uninstall.
	InstalledAt time.Time
	UpdatedAt   time.Time
}

// PluginRepository owns sys_plugin, sys_plugin_migration and the idempotent
// bootstrap DDL that creates them on both fresh and existing databases.
type PluginRepository struct {
	db      *DB
	queries *sqlcstore.Queries
}

// NewPluginRepository binds the generated queries to a database handle.
func NewPluginRepository(db *DB) *PluginRepository {
	return &PluginRepository{db: db, queries: sqlcstore.New(newSessionDBTX(db))}
}

// bootstrapStatements must stay idempotent: they run on every startup, against
// a brand-new database and against one created months ago.
//
// New schema changes do not go here. They go in migrations/NNN_name.sql (applied
// once, recorded in schema_migration) and in schema/tables.sql. These statements
// stay because an existing database is baselined — historical files are stamped
// applied and are not replayed — so a repair that lived only in an old file
// still has to be asserted on every start.
var bootstrapStatements = []string{
	// Migration 084: rename the scheduled-job attempt log. Placed first because
	// every statement below already addresses the new name, so an existing
	// database must be renamed before they run.
	sqlQuery("NewPluginRepositoryExecSysJobLog"),

	// Column rename from migrations/026_rename_description_to_remark.sql, repeated
	// here and placed first because bootstrap runs on every start while migrations
	// only run against an empty volume: an existing database would otherwise still
	// have description when the seeds below reference remark.
	sqlQuery("NewPluginRepositoryExecColumns2"),
	// Boolean conversion from migrations/027_is_columns_to_boolean.sql, also
	// repeated here for databases that never ran the file. The partial index
	// depends on is_default in its predicate and must be dropped first; it is
	// recreated below once every flag has become BOOLEAN.
	sqlQuery("NewPluginRepositoryDropUkDictItemDefault"),
	sqlQuery("NewPluginRepositoryExecCurrentType"),
	// Enable/disable and flag boolean conversion from migrations/093_enabled_boolean.sql,
	// repeated here for databases that never ran the file.
	sqlQuery("NewPluginRepositoryDropIdxStorageDefault"),
	sqlQuery("NewPluginRepositoryExecColumns3"),
	// Both names exist depending on whether 084_rename_job_log ran. Drop them
	// before the type change: `success = ANY(ARRAY[0,1])` is re-parsed against
	// BOOLEAN and fails with `boolean = integer`.
	sqlQuery("NewPluginRepositoryAlterSysScheduledJobLog"),
	sqlQuery("NewPluginRepositoryAlterSysScheduledJobLog2"),
	sqlQuery("NewPluginRepositoryExecBooleanFlags"),
	sqlQuery("NewPluginRepositoryCreateIdxStorageDefault"),
	// Data scope conversion from migrations/028_role_data_scope_smallint.sql,
	// repeated here for existing databases that never ran the file (migrations
	// only run on an empty volume). Without it data_scope stays VARCHAR while
	// sqlc scans it as int16 and every role query fails with code 500.
	sqlQuery("NewPluginRepositoryExecCurrentType2"),
	// A column default of 1 defeats app_fill_tenant_id: an INSERT that omits
	// tenant_id lands in tenant 1 even when the session belongs elsewhere.
	// Drop stale defaults on existing databases before the seeds below run.
	sqlQuery("NewPluginRepositoryExecColumns4"),
	sqlQuery("NewPluginRepositoryCreateSysPlugin"),
	// Install marks a plugin without enabling it; older databases lack the column.
	sqlQuery("NewPluginRepositoryAlterSysPlugin"),
	sqlQuery("NewPluginRepositoryCreateSysPluginMigration"),
	// '' = core menu (always visible). The default backfills existing rows
	// without a table rewrite on PG 11+.
	sqlQuery("NewPluginRepositoryAlterSysMenu"),
	sqlQuery("NewPluginRepositoryCreateIdxMenuPluginId"),
	// Permission buttons carry the endpoint they guard. Owned by the startup
	// sync (see SyncPermissionMenus), never by the admin UI.
	sqlQuery("NewPluginRepositoryAlterSysMenu2"),
	sqlQuery("NewPluginRepositoryAlterSysMenu3"),
	// Dropped from the schema (see migrations/030): none of these was ever read
	// back as behaviour an administrator could control.
	sqlQuery("NewPluginRepositoryAlterSysMenu4"),
	sqlQuery("NewPluginRepositoryAlterSysMenu5"),
	sqlQuery("NewPluginRepositoryAlterSysMenu6"),
	sqlQuery("NewPluginRepositoryAlterSysMenu7"),
	// Sidebar visibility came back in migrations/060. Keep the bootstrap
	// idempotent for databases that predate the migration; UPDATE is never
	// issued here so an administrator's choice survives restarts.
	sqlQuery("NewPluginRepositoryAlterSysMenu8"),
	// 1 = the row belongs to the route-table sync. Existing rows start at 0 and
	// are flipped by the first sync, which is harmless: the sync only refuses to
	// retire rows it owns, and everything it owns is re-declared on every boot.
	sqlQuery("NewPluginRepositoryAlterSysMenu9"),
	// Dead since permission codes moved to sys_menu.code: the column was never
	// populated by the seed and never read by any query.
	sqlQuery("NewPluginRepositoryAlterSysMenu10"),
	// Dropped from the schema (see migrations/033): the external notification
	// channel plugin was retired. These run on every startup because migrations
	// only touch an empty PGDATA.
	sqlQuery("NewPluginRepositoryDropSysUserNotifyPref"),
	sqlQuery("NewPluginRepositoryDropNotifyLog"),
	sqlQuery("NewPluginRepositoryDropNotifyTemplate"),
	sqlQuery("NewPluginRepositoryDropNotifyChannel"),
	// Webhooks and API tokens were retired (see migrations/037). Migrations
	// only touch an empty PGDATA, so existing databases need the drop here.
	sqlQuery("NewPluginRepositoryDropSysWebhook"),
	sqlQuery("NewPluginRepositoryDropSysApiToken"),
	sqlQuery("NewPluginRepositoryDeleteSysConfig"),
	sqlQuery("NewPluginRepositoryDeleteSysPlanEntitlement"),
	// Feature switches retired (see migrations/088). Quota.* entitlements stay.
	sqlQuery("NewPluginRepositoryDeleteSysConfig2"),
	sqlQuery("NewPluginRepositoryDeleteSysPlanEntitlement2"),
	// Error logs were retired (see migrations/038). Existing databases need
	// the table dropped here because migrations only touch an empty PGDATA.
	sqlQuery("NewPluginRepositoryDropSysErrorLog"),
	// The bootstrap administrator is global rather than department-scoped
	// (see migrations/039). The internal marker makes this a one-time repair,
	// so a department chosen later through the UI survives subsequent restarts.
	sqlQuery("NewPluginRepositoryExecSysConfig"),
	// Business keys are unique among LIVE rows only (see schema/tables.sql).
	// A database created before this change still carries a table constraint
	// that keeps a deleted row's code occupied, which made "delete a record,
	// then create it again with the same code" fail with a duplicate-key
	// error. Dropping the constraint and installing the partial index fixes
	// that in place: the tombstones survive, the codes they hold do not block
	// new records. Both halves are no-ops on a database built from the current
	// migrations, so this block can stay forever.
	//
	// Migration 049: dictionaries become one global catalog. Run before the
	// unique indexes below are rebuilt — an old database holds one row per
	// (tenant, code), which cannot satisfy a global unique index. Existing
	// items are merged into the surviving type (live rows, highest tenant id),
	// so no tenant's labels are lost. Idempotent: fresh installs have no
	// tenant_id column and skip the whole block.
	sqlQuery("NewPluginRepositoryExecColumns5"),

	// Migration 050: scheduled jobs become one global catalog. Same pattern as
	// dictionaries: merge duplicate codes, drop tenant_id / RLS, rebuild keys.
	sqlQuery("NewPluginRepositoryExecColumns6"),

	// Department, position and role codes are unique per tenant.
	// Username, menu, dictionary and job codes stay global. tenant_id has to
	// exist before the tenant-scoped indexes are rebuilt.
	sqlQuery("NewPluginRepositoryAlterSysDepartment"),
	sqlQuery("NewPluginRepositoryAlterSysPosition"),
	sqlQuery("NewPluginRepositoryAlterSysRole"),
	sqlQuery("NewPluginRepositoryAlterSysDepartment2"),
	sqlQuery("NewPluginRepositoryDropUkDepartmentCode"),
	sqlQuery("NewPluginRepositoryCreateUkDepartmentCode"),
	sqlQuery("NewPluginRepositoryAlterSysPosition2"),
	sqlQuery("NewPluginRepositoryDropUkPositionCode"),
	sqlQuery("NewPluginRepositoryCreateUkPositionCode"),
	sqlQuery("NewPluginRepositoryAlterSysUser"),
	sqlQuery("NewPluginRepositoryDropUkUserUsername"),
	sqlQuery("NewPluginRepositoryCreateUkUserUsername"),
	sqlQuery("NewPluginRepositoryExecColumns7"),
	sqlQuery("NewPluginRepositoryAlterSysUser2"),
	sqlQuery("NewPluginRepositoryAlterSysUser3"),
	sqlQuery("NewPluginRepositoryAlterSysRole2"),
	sqlQuery("NewPluginRepositoryDropUkRoleCode"),
	sqlQuery("NewPluginRepositoryCreateUkRoleCode"),
	sqlQuery("NewPluginRepositoryAlterSysMenu11"),
	sqlQuery("NewPluginRepositoryCreateUkMenuCode"),
	sqlQuery("NewPluginRepositoryAlterSysDictType"),
	sqlQuery("NewPluginRepositoryDropUkDictTypeCode"),
	sqlQuery("NewPluginRepositoryCreateUkDictTypeCode"),
	sqlQuery("NewPluginRepositoryAlterSysDictItem"),
	sqlQuery("NewPluginRepositoryDropUkDictItemValue"),
	sqlQuery("NewPluginRepositoryCreateUkDictItemValue"),
	// A dictionary type keeps at most one default item among LIVE rows. The
	// dedupe must run before the index: a database written by older builds may
	// hold several is_default=TRUE rows in one type, and the unique index would
	// refuse to build over them. The survivor is the first row in sort order
	// (id breaks ties), which is what the UI has always rendered as the
	// default. Idempotent: re-runs find nothing to clear.
	sqlQuery("NewPluginRepositoryUpdateSysDictItem"),
	sqlQuery("NewPluginRepositoryAlterSysDictItem2"),
	sqlQuery("NewPluginRepositoryCreateUkDictItemDefault"),
	// Global datetime display pattern used by the admin UI.
	sqlQuery("NewPluginRepositoryInsertSysConfig"),
	// Site identity shown in the footer when the user enables it.
	sqlQuery("NewPluginRepositoryInsertSysConfig2"),
	// The self-explanatory footer fields lost their help text; clear the
	// stored message IDs so older databases do not leak them through the API.
	sqlQuery("NewPluginRepositoryUpdateSysConfig"),
	// Captcha style as a numeric enum: 0 = off, 1/2/3 = slide/click/rotate.
	// Bootstrap runs on every start, migrations only on an empty volume, so an
	// existing database needs this statement to get the config row at all.
	sqlQuery("NewPluginRepositoryInsertSysConfig3"),
	// Scheduled notice delivery: push when publish_at becomes due.
	// Historical already-visible rows are marked notified by the dispatcher
	// startup backfill so upgrading does not re-blast every published notice.
	sqlQuery("NewPluginRepositoryAlterSysNotice"),
	sqlQuery("NewPluginRepositoryCreateIdxNoticeDueNotify"),
	// Undo the short-lived scheduled_at split (mirrors
	// migrations/034_drop_notice_scheduled_at.sql). Idempotent when the column
	// was never added.
	sqlQuery("NewPluginRepositoryExecColumns8"),
	// Job identity is the row id. Move the translation anchor from job.<code>
	// to job.<id> before dropping the column; the view must stop selecting the
	// column first or Postgres refuses the DROP with a dependency error.
	sqlQuery("NewPluginRepositoryExecColumns9"),
	// notice.notify_due duplicated the in-process due-notice dispatcher, so it
	// is no longer seeded and existing rows are retired on boot.
	sqlQuery("DeleteRetiredNoticeNotifyJob"),
	// Auto-publish: drafts with a past-due publish_at become published, then
	// the due-notify dispatcher delivers them.
	sqlQuery("NewPluginRepositoryInsertSysScheduledJob2"),
	// 清理到期租户 (tenant.purge_due) is retired: no longer seeded, existing
	// rows are removed on boot.
	sqlQuery("DeleteRetiredTenantPurgeJob"),
	// Daily: job attempt logs older than 30 days. sys_scheduled_job_log has one row per
	// attempt and no other retention path, so without this job it grows forever.
	sqlQuery("NewPluginRepositoryInsertSysScheduledJob6"),
	// Multi-tenant schema (migrations/013_multitenant.sql).
	// FORCE ROW LEVEL SECURITY applies to the table owner, so Bootstrap must
	// SET app.rls_bypass=on before these statements run.
	sqlQuery("NewPluginRepositoryCreateAppCurrentTenantId"),
	sqlQuery("NewPluginRepositoryCreateAppRlsBypass"),
	sqlQuery("NewPluginRepositoryCreateAppFillTenantId"),
	// trg_department_parent_tenant sorts before trg_fill_tenant_id, so the
	// parent check must resolve the tenant from the session instead of reading
	// NEW.tenant_id (which is still NULL at that point). Otherwise a child
	// department is rejected as "outside tenant <NULL>" on every insert.
	sqlQuery("NewPluginRepositoryCreateAppCheckDepartmentParentTenant"),
	sqlQuery("NewPluginRepositoryCreateSysTenant"),
	sqlQuery("NewPluginRepositoryAlterSysTenant"),
	// Scheduled tenant purge was removed; drop its columns on older databases.
	sqlQuery("NewPluginRepositoryDropSysTenantPurge"),
	sqlQuery("NewPluginRepositoryAlterSysTenant4"),
	sqlQuery("NewPluginRepositoryCreateSysTenantMember"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember2"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember3"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember4"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember5"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember6"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember7"),
	sqlQuery("NewPluginRepositoryCreateIdxTenantMemberUserLastUsed"),
	sqlQuery("NewPluginRepositoryCreateSysPlan"),
	sqlQuery("NewPluginRepositoryCreateSysPlanEntitlement"),
	sqlQuery("NewPluginRepositoryCreateSysTenantSubscription"),
	sqlQuery("NewPluginRepositoryAlterSysTenantSubscription"),
	sqlQuery("NewPluginRepositoryAlterSysTenantSubscription2"),
	sqlQuery("NewPluginRepositoryCreateSysUsageCounter"),
	sqlQuery("NewPluginRepositoryCreateSysTenantQuota"),
	sqlQuery("NewPluginRepositoryCreateSysTenantImpersonation"),
	// 013_multitenant.sql dropped this column, but 017_refresh_token_tenant.sql
	// restored it because a refresh session must remember its tenant. Keep the
	// repair idempotent: add-if-missing, never drop (dropping here undid 017 on
	// every boot and broke login with "column tenant_id does not exist").
	sqlQuery("NewPluginRepositoryAlterSysRefreshToken"),
	sqlQuery("NewPluginRepositoryAlterSysUserRole"),
	sqlQuery("NewPluginRepositoryAlterSysUserPosition"),
	sqlQuery("NewPluginRepositoryAlterSysRoleDepartment"),
	sqlQuery("NewPluginRepositoryAlterSysRoleMenu"),
	sqlQuery("NewPluginRepositoryAlterSysFile"),
	// FILE-QUOTA-001: delete releases quota only for files whose bytes were
	// charged at upload time; see migrations/089_file_quota_consumed.sql.
	sqlQuery("NewPluginRepositoryAlterSysFile2"),
	sqlQuery("NewPluginRepositoryAlterSysFileReference"),
	sqlQuery("NewPluginRepositoryAlterSysNotice2"),
	sqlQuery("NewPluginRepositoryAlterSysNoticeRead"),
	sqlQuery("NewPluginRepositoryAlterSysNotification"),
	sqlQuery("NewPluginRepositoryAlterSysOperationLog"),
	sqlQuery("NewPluginRepositoryExec"),
	// sys_config is platform-global (migrations/074). Drop the old mixed
	// tenant_id column/RLS if an upgraded database still carries them, then
	// keep a single unique key on config_key.
	sqlQuery("NewPluginRepositoryExecColumns12"),
	sqlQuery("NewPluginRepositoryDrop"),
	sqlQuery("NewPluginRepositoryDrop2"),
	sqlQuery("NewPluginRepositoryDropAppFillConfigTenantId"),
	// Tenant overrides of platform keys (migrations/074). Empty until a key
	// is allowlisted for tenant writes.
	sqlQuery("NewPluginRepositoryCreateSysTenantConfig"),
	sqlQuery("NewPluginRepositoryCreateIdxTenantConfigTenant"),
	sqlQuery("NewPluginRepositoryAlterSysConfigLog"),
	// AUDIT-TENANT-011: the config-change log is tenant data. tenant_id 0 rows
	// (platform-scope changes) stay reachable only through the bypass identity.
	sqlQuery("NewPluginRepositoryCreateIdxConfigLogTenantCreated"),
	sqlQuery("NewPluginRepositoryAlterSysConfigLog2"),
	sqlQuery("NewPluginRepositoryAlterSysConfigLog3"),
	sqlQuery("NewPluginRepositoryDrop3"),
	sqlQuery("NewPluginRepositoryCreate"),
	// Tenant-overridable gate (migrations/081 + 082). Basic site identity and
	// the notice revoke window are allowlisted; security policy stays platform-only.
	sqlQuery("NewPluginRepositoryAlterSysConfig"),
	sqlQuery("NewPluginRepositoryUpdateSysConfig2"),
	sqlQuery("NewPluginRepositoryUpdateSysConfig3"),
	sqlQuery("NewPluginRepositoryDeleteSysTenantConfig"),
	// 租户计划清除期 (system.scheduledPurgeDays) is retired; remove the
	// config row and any tenant override on boot.
	sqlQuery("DeleteRetiredScheduledPurgeConfig"),
	sqlQuery("DeleteRetiredScheduledPurgeTenantConfig"),
	sqlQuery("NewPluginRepositoryAlterSysTenant5"),
	sqlQuery("NewPluginRepositoryDropUkTenantCode"),
	sqlQuery("NewPluginRepositoryCreateUkTenantCode"),
	sqlQuery("NewPluginRepositoryCreateUkPlanCode"),
	sqlQuery("NewPluginRepositoryCreateUkPlanEntitlement"),
	// One open subscription per tenant. 013 only covered 'active', so a trial
	// or overdue row could coexist with another and the lifecycle read had to
	// pick one by ORDER BY id DESC.
	sqlQuery("NewPluginRepositoryDropUkTenantSubscriptionActive"),
	sqlQuery("NewPluginRepositoryCreateUkTenantSubscriptionOpen"),
	sqlQuery("NewPluginRepositoryCreateIdxTenantMemberUser"),
	sqlQuery("NewPluginRepositoryCreateIdxTenantImpersonationOpen"),
	sqlQuery("NewPluginRepositoryInsertSysPlan"),
	sqlQuery("NewPluginRepositoryInsertSysPlanEntitlement"),
	sqlQuery("NewPluginRepositoryInsertSysTenant"),
	// Same backfill as migrations/015_tenant_domains.sql. Runs after the
	// default tenant exists so a fresh database gets slug 'default' too.
	sqlQuery("NewPluginRepositoryExecSysTenant"),
	sqlQuery("NewPluginRepositoryAlterSysTenant6"),
	sqlQuery("NewPluginRepositoryDropUkTenantSlug"),
	sqlQuery("NewPluginRepositoryCreateUkTenantSlug"),
	sqlQuery("NewPluginRepositoryCreateSysTenantDomain"),
	sqlQuery("NewPluginRepositoryCreateUkTenantDomainHost"),
	sqlQuery("NewPluginRepositoryCreateIdxTenantDomainTenant"),
	// Running rows are the only ones the stale-run reaper touches, and there
	// are only a handful of them at any moment, so this partial index stays
	// nearly empty while keeping the full-tick sweep off the main log index.
	sqlQuery("NewPluginRepositoryCreateIdxJobLogUnfinished"),
	sqlQuery("NewPluginRepositoryInsertSysTenantSubscription"),
	// Soft-deleted accounts must not keep or regain memberships. Clean
	// legacy orphans first, then install the write guard (migrations/076),
	// then seed only live users into the default tenant.
	sqlQuery("NewPluginRepositoryDeleteSysTenantMember"),
	sqlQuery("NewPluginRepositoryCreateAppGuardDeletedUserMembership"),
	sqlQuery("NewPluginRepositoryDrop4"),
	sqlQuery("NewPluginRepositoryCreateON"),
	sqlQuery("NewPluginRepositoryInsertSysTenantMember"),
	// Bootstrap memberships are inserted directly, so realign tenant 1's seat
	// counter with the rows that exist. Without this a later unbind would
	// decrement a counter that never counted these members.
	sqlQuery("NewPluginRepositoryUpdateSysTenantQuota"),
	// ---------------------------------------------------------------------
	// 019_tenant_lifecycle, repeated here because migrations only run against
	// an empty data directory: an existing deployment reaches its schema
	// through this list or not at all.
	// ---------------------------------------------------------------------
	// Platform staff are people, not a membership flag. No tenant_id and no
	// RLS: the directory is global, like sys_tenant_domain.
	sqlQuery("NewPluginRepositoryCreateSysPlatformOperator"),
	sqlQuery("NewPluginRepositoryInsertSysPlatformOperator"),
	sqlQuery("NewPluginRepositoryInsertSysPlatformOperator2"),
	sqlQuery("NewPluginRepositoryCreateSysTenantInvite"),
	sqlQuery("NewPluginRepositoryCreateUkTenantInviteToken"),
	sqlQuery("NewPluginRepositoryCreateIdxTenantInviteTenant"),
	sqlQuery("NewPluginRepositoryCreateUkTenantInvitePendingEmail"),
	// Server-side invite email delivery (platform/mailer). Empty status means
	// "created before mail delivery existed" or "mail disabled at creation";
	// the frontend renders it as a dash rather than a failure.
	sqlQuery("NewPluginRepositoryAlterSysTenantInvite"),
	sqlQuery("NewPluginRepositoryAlterSysTenantInvite2"),
	sqlQuery("NewPluginRepositoryAlterSysTenantInvite3"),
	// Optional target account for "pick an existing user" invites. Null means
	// the link is open (any signed-in account may accept, subject to email).
	sqlQuery("NewPluginRepositoryAlterSysTenantInvite4"),
	sqlQuery("NewPluginRepositoryCreateIdxTenantInvitePendingUser"),
	sqlQuery("NewPluginRepositoryAlterSysTenantInvite5"),
	// Heal tenants that have an administrator flag but no built-in tenant_admin
	// role. Tenants provisioned before the role existed (the bootstrap tenant 1
	// among them) could not be repaired from the UI: binding the flag to the
	// missing role failed and surfaced as "member not found". The statement below
	// then binds the freshly created role, and the boot menu sync grants it the
	// plan-bounded pages. Idempotent for fresh installs.
	sqlQuery("NewPluginRepositoryInsertSysRole"),
	// Heal flag-only tenant admins: is_tenant_admin without the built-in
	// tenant_admin role left the sidebar empty. Idempotent for fresh installs.
	sqlQuery("NewPluginRepositoryInsertSysUserRole"),
	// Outbound mail audit trail (migrations/073). Created here as well because
	// migrations only run against an empty volume: an existing database would
	// otherwise get the 邮件日志 menu with no table behind it.
	//
	// No app_fill_tenant_id trigger on purpose. tenant_id is always written
	// explicitly (0 = the settings-page test mail, which is platform-global),
	// and the trigger refuses 0 whenever the session has no tenant set — a
	// platform send would then fail instead of recording the row.
	sqlQuery("NewPluginRepositoryCreateSysMailLog"),
	sqlQuery("NewPluginRepositoryAlterSysMailLog"),
	// Mail logs reference the sys_mail_config account that sent them (098).
	sqlQuery("NewPluginRepositoryAlterSysMailLog4"),
	// Send-attempt start time (099), distinct from the row-write created_at.
	sqlQuery("NewPluginRepositoryAlterSysMailLog5"),
	// Mail templates (100): catalogue + per-language override tables and the
	// mail-log snapshot columns. Created here too because migrations only run
	// against an empty volume.
	sqlQuery("NewPluginRepositoryCreateSysMailTemplate"),
	sqlQuery("NewPluginRepositoryCreateSysMailTemplateContent"),
	sqlQuery("NewPluginRepositoryAlterSysMailLog6"),
	sqlQuery("NewPluginRepositoryAlterSysMailLog7"),
	sqlQuery("NewPluginRepositoryCreateIdxMailLogTenantCreated"),
	sqlQuery("NewPluginRepositoryCreateIdxMailLogCreated"),
	sqlQuery("NewPluginRepositoryAlterSysMailLog2"),
	sqlQuery("NewPluginRepositoryAlterSysMailLog3"),
	sqlQuery("NewPluginRepositoryDrop5"),
	sqlQuery("NewPluginRepositoryCreate2"),
	// Page-view beacon for workbench PV/UV (migrations/077). Created here too
	// because migrations only run against an empty volume. tenant_id is always
	// written explicitly under the request transaction; no fill trigger.
	sqlQuery("NewPluginRepositoryCreateSysPageView"),
	sqlQuery("NewPluginRepositoryCreateIdxPageViewTenantCreated"),
	sqlQuery("NewPluginRepositoryCreateIdxPageViewTenantCreatedUser"),
	sqlQuery("NewPluginRepositoryAlterSysPageView"),
	sqlQuery("NewPluginRepositoryAlterSysPageView2"),
	sqlQuery("NewPluginRepositoryDrop6"),
	sqlQuery("NewPluginRepositoryCreate3"),
	// System-level mail service (SMTP engine in platform/mailer). tenant_id 0
	// keeps the rows platform-global; the password is SecretBox-encrypted by
	// the config update handler like every other is_secret value.
	sqlQuery("NewPluginRepositoryInsertSysConfig4"),
	// Invite links use the tenant domain / slug host; the old baseUrl key and
	// the retired SMTP on/off + sender fields have no consumer left.
	sqlQuery("NewPluginRepositoryDeleteSysConfig3"),
	// Notice revoke window (migrations/012). Seeded here so bootstrap-only
	// repair paths still get the row and the tenant_overridable flag above.
	sqlQuery("NewPluginRepositoryInsertSysConfig5"),
	sqlQuery("NewPluginRepositoryUpdateSysConfig4"),
	// The FK needs a unique key on the parent pair. Creating it here also
	// repairs a database that predates 016 on the upgrade path.
	sqlQuery("NewPluginRepositoryCreateUkDepartmentTenantId"),
	sqlQuery("NewPluginRepositoryExecSysTenantInvite"),
	sqlQuery("NewPluginRepositoryAlterSysPlan"),
	sqlQuery("NewPluginRepositoryCreateSysPlanVersion"),
	sqlQuery("NewPluginRepositoryCreateUkPlanVersion"),
	sqlQuery("NewPluginRepositoryCreateIdxPlanVersionPlan"),
	sqlQuery("NewPluginRepositoryAlterSysTenantSubscription3"),
	sqlQuery("NewPluginRepositoryAlterSysTenantSubscription4"),
	// Pin existing plans and subscriptions to a snapshot so a later catalogue
	// edit cannot retroactively change what a subscriber bought.
	sqlQuery("NewPluginRepositoryInsertSysPlanVersion"),
	sqlQuery("NewPluginRepositoryUpdateSysTenantSubscription"),
	sqlQuery("NewPluginRepositoryCreateIdxUsageCounterTenant"),
	// Drop billing skeleton / unused override tables left from older boots.
	sqlQuery("NewPluginRepositoryDropSysPaymentEvent"),
	sqlQuery("NewPluginRepositoryDropSysInvoice"),
	sqlQuery("NewPluginRepositoryDropSysTenantEntitlement"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu"),

	// The seat quota is the one limit that predates usage metering, so its
	// used_value can disagree with the real member count. Align it once.
	sqlQuery("NewPluginRepositoryUpdateSysTenantQuota2"),
	sqlQuery("NewPluginRepositoryExecAppFillTenantId"),
	// sys_config is platform-global: no fill trigger and no RLS.
	sqlQuery("NewPluginRepositoryDrop7"),
	sqlQuery("NewPluginRepositoryDrop8"),
	sqlQuery("NewPluginRepositoryDrop9"),
	sqlQuery("NewPluginRepositoryAlterSysConfig2"),
	sqlQuery("NewPluginRepositoryAlterSysConfig3"),
	sqlQuery("NewPluginRepositoryAlterSysTenant7"),
	sqlQuery("NewPluginRepositoryAlterSysTenant8"),
	sqlQuery("NewPluginRepositoryDrop10"),
	sqlQuery("NewPluginRepositoryCreate4"),
	// Platform console. Super administrators see every visible menu
	// (ListAllVisibleMenus). These rows are not granted in sys_role_menu, so
	// other roles do not see them.
	sqlQuery("NewPluginRepositoryInsertSysMenu"),
	sqlQuery("NewPluginRepositoryInsertSysMenu2"),
	sqlQuery("NewPluginRepositoryInsertSysMenu3"),
	sqlQuery("NewPluginRepositoryInsertSysMenu4"),
	// Membership management lives under 系统管理 (2026-12-04). 组织权限 was
	// folded into 系统管理, so a member sits next to users, departments, roles
	// and notices. It must exist as a page before the permission sync runs,
	// because system:member:* buttons declare MenuCode=system_member: an
	// unresolvable parent would abort the boot for a core route.
	sqlQuery("NewPluginRepositoryInsertSysMenu5"),
	// The single authority on where 成员管理 lives. Older installs may still
	// hang it under 组织权限 or 平台管理, so re-parent those rows here instead
	// of adding a second, opposed UPDATE further down this list.
	sqlQuery("NewPluginRepositoryUpdateSysMenu2"),
	sqlQuery("NewPluginRepositoryInsertSysRoleMenu"),
	// 邀请记录 is an audit page (2026-12-04): it lists every invitation and what
	// happened to it, so it belongs under 运维审计 rather than 成员管理. Issuing an
	// invitation stays on 成员管理, next to the member list it feeds. The page
	// reuses the system:member:* buttons, so no new permission code is added.
	// Sort 50 puts it first under 运维审计, above 在线用户 (sort 51).
	sqlQuery("NewPluginRepositoryInsertSysMenu6"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu3"),
	sqlQuery("NewPluginRepositoryInsertSysRoleMenu2"),
	// 邮件日志 sits directly under 邀请记录 (50). The three existing operations
	// pages shift down by one so the order stays 邀请记录 → 邮件日志 → 在线用户.
	sqlQuery("NewPluginRepositoryInsertSysMenu7"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu4"),
	sqlQuery("NewPluginRepositoryInsertSysRoleMenu3"),
	// 租户设置 sits under 系统管理 after 成员管理 (27) (migrations/081).
	sqlQuery("NewPluginRepositoryInsertSysMenu8"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu5"),
	sqlQuery("NewPluginRepositoryInsertSysRoleMenu4"),
	// The merged 系统管理 directory lands on its first page: 成员管理 (sort 21)
	// now sits ahead of 部门管理 (22).
	sqlQuery("NewPluginRepositoryUpdateSysMenu6"),

	// ---- schema hardening (migrations/022_schema_hardening.sql) ----------
	// 016's tenant-composite FKs lived only in its own file. Historical files are
	// baselined rather than replayed, so a database that never ran 016 would
	// keep missing them. Parent keys and FKs are (re)created here on every
	// start, which is also what keeps future rebuilds honest.
	sqlQuery("NewPluginRepositoryCreateUkDepartmentTenantId2"),
	sqlQuery("NewPluginRepositoryCreateUkPositionTenantId"),
	sqlQuery("NewPluginRepositoryCreateUkRoleTenantId"),
	sqlQuery("NewPluginRepositoryCreateUkFileTenantId"),
	sqlQuery("NewPluginRepositoryCreateUkNoticeTenantId"),
	// A child row that already points outside its tenant cannot satisfy the FK.
	// The reference is already invisible under RLS, so removing it loses
	// nothing; leaving it would block the constraint forever.
	sqlQuery("NewPluginRepositoryDeleteSysUserRole"),
	sqlQuery("NewPluginRepositoryDeleteSysUserPosition"),
	sqlQuery("NewPluginRepositoryDeleteSysRoleDepartment"),
	sqlQuery("NewPluginRepositoryDeleteSysFileReference"),
	sqlQuery("NewPluginRepositoryDeleteSysNoticeRead"),
	sqlQuery("NewPluginRepositoryDeleteSysScheduledJobLog"),
	sqlQuery("NewPluginRepositoryExecSysUserRole"),
	sqlQuery("NewPluginRepositoryExecSysUserPosition"),
	sqlQuery("NewPluginRepositoryExecSysRoleDepartment"),
	sqlQuery("NewPluginRepositoryExecSysDictItem"),
	sqlQuery("NewPluginRepositoryExecSysFileReference"),
	sqlQuery("NewPluginRepositoryExecSysNoticeRead"),
	sqlQuery("NewPluginRepositoryExecSysScheduledJobLog"),
	// Contact addresses are login/invite identities: a duplicate would make
	// `WHERE email = $1 LIMIT 1` bind an invite to an arbitrary account.
	sqlQuery("NewPluginRepositoryCreateUkUserEmail"),
	sqlQuery("NewPluginRepositoryCreateUkUserMobile"),
	sqlQuery("NewPluginRepositoryExecSysUser"),
	sqlQuery("NewPluginRepositoryExecSysTenantQuota"),
	// A single-column index on a nullable timestamp is never chosen for
	// `deleted_at IS NULL` (selectivity ~1) and only costs writes.
	sqlQuery("NewPluginRepositoryDropIdxDepartmentDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxPositionDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxUserDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxRoleDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxMenuDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxDictTypeDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxDictItemDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxAuthProviderDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxStorageDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxFileDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxNoticeDeleted"),
	sqlQuery("NewPluginRepositoryDropIdxScheduledJobDeleted"),
	// RLS appends `tenant_id = app_current_tenant_id()` to every statement, so
	// the hot paths need tenant_id first.
	sqlQuery("NewPluginRepositoryCreateIdxNotificationTenantUser"),
	sqlQuery("NewPluginRepositoryCreateIdxOperationLogTenantCreated"),
	sqlQuery("NewPluginRepositoryCreateIdxLoginLogTenantCreated"),
	sqlQuery("NewPluginRepositoryCreateIdxNoticeTenantStatus"),
	sqlQuery("NewPluginRepositoryCreateIdxFileTenantCreated"),
	sqlQuery("NewPluginRepositoryDropIdxJobLogTenantJob"),
	sqlQuery("NewPluginRepositoryCreateIdxJobLogJob"),
	sqlQuery("NewPluginRepositoryCreateIdxFileReferenceTenantBusiness"),
	sqlQuery("NewPluginRepositoryDropIdxNotificationUserCreated"),
	sqlQuery("NewPluginRepositoryDropIdxFileReferenceBusiness"),
	// updated_at used to be maintained by hand in every statement. The trigger
	// only stamps when the statement did not set the column itself, so an
	// explicit SET updated_at (imports, backfills) still wins.
	sqlQuery("NewPluginRepositoryCreateAppTouchUpdatedAt"),
	sqlQuery("NewPluginRepositoryExecPgClass"),
	sqlQuery("NewPluginRepositoryAlterSysTenantInvite6"),
	sqlQuery("NewPluginRepositoryAlterSysTenantInvite7"),

	// ---- actor audit columns (migrations/023_actor_audit_columns.sql) ----
	// created_by/updated_by for tables a person maintains. 0 = no user
	// context (bootstrap, seed, plugin migration, scheduled job). No FK: 0 is
	// a sentinel, users are soft-deleted and platform operators act across
	// tenants. No trigger: system writes such as last_login_at, token_version
	// and quota counters must not overwrite the last human editor, so every
	// statement a person triggers sets updated_by itself.
	sqlQuery("NewPluginRepositoryAlterSysDepartment3"),
	sqlQuery("NewPluginRepositoryAlterSysDepartment4"),
	sqlQuery("NewPluginRepositoryAlterSysPosition3"),
	sqlQuery("NewPluginRepositoryAlterSysPosition4"),
	sqlQuery("NewPluginRepositoryAlterSysUser4"),
	sqlQuery("NewPluginRepositoryAlterSysUser5"),
	sqlQuery("NewPluginRepositoryAlterSysRole3"),
	sqlQuery("NewPluginRepositoryAlterSysRole4"),
	sqlQuery("NewPluginRepositoryAlterSysDictType2"),
	sqlQuery("NewPluginRepositoryAlterSysDictType3"),
	sqlQuery("NewPluginRepositoryAlterSysDictItem3"),
	sqlQuery("NewPluginRepositoryAlterSysDictItem4"),
	sqlQuery("NewPluginRepositoryAlterSysConfig4"),
	sqlQuery("NewPluginRepositoryAlterSysConfig5"),
	sqlQuery("NewPluginRepositoryAlterSysAuthProvider"),
	sqlQuery("NewPluginRepositoryAlterSysAuthProvider2"),
	sqlQuery("NewPluginRepositoryAlterSysStorageConfig"),
	sqlQuery("NewPluginRepositoryAlterSysStorageConfig2"),
	// migrations/087. Kept here because a baselined database does not replay it.
	sqlQuery("NewPluginRepositoryAlterSysStorageConfig3"),
	sqlQuery("NewPluginRepositoryCreateIdxUserAvatarFile"),
	sqlQuery("NewPluginRepositoryAlterSysScheduledJob"),
	sqlQuery("NewPluginRepositoryAlterSysScheduledJob2"),
	// Editor only: menu rows are mostly written by the route sync, and quota
	// counters by the request path, so there is no meaningful creator.
	sqlQuery("NewPluginRepositoryAlterSysMenu12"),
	sqlQuery("NewPluginRepositoryAlterSysTenantQuota"),
	// sys_notice already had created_by. revoked_by keeps "who revoked it"
	// separate from "who edited it last".
	sqlQuery("NewPluginRepositoryAlterSysNotice3"),
	sqlQuery("NewPluginRepositoryAlterSysNotice4"),
	sqlQuery("NewPluginRepositoryUpdateSysNotice"),

	// ---- tenant, billing and membership audit columns
	// (migrations/024_tenant_billing_audit.sql) ----
	// The same convention as 023. Signup, provisioning, the free-plan seeds
	// and subscription transitions leave 0: no user is behind them.
	sqlQuery("NewPluginRepositoryAlterSysTenant9"),
	sqlQuery("NewPluginRepositoryAlterSysTenant10"),
	sqlQuery("NewPluginRepositoryAlterSysTenantDomain"),
	sqlQuery("NewPluginRepositoryAlterSysTenantDomain2"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember8"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember9"),
	sqlQuery("NewPluginRepositoryAlterSysPlan2"),
	sqlQuery("NewPluginRepositoryAlterSysPlan3"),
	sqlQuery("NewPluginRepositoryAlterSysPlanEntitlement"),
	sqlQuery("NewPluginRepositoryAlterSysPlanEntitlement2"),

	// ---- department note field (migrations/025_department_remark.sql) ----
	// Display-only: no logic branches on it, so an empty string is a valid value
	// for every existing department. The column used to be named description;
	// migrations/026_rename_description_to_remark.sql renames it on existing
	// databases and merges the value when both columns are present.
	sqlQuery("NewPluginRepositoryAlterSysDepartment5"),

	// ---- audit column on every table (migrations/031_actor_audit_all_tables.sql) ----
	// 023/024 enumerated the business tables. The rule is now uniform: any table
	// with created_at gets created_by and any table with updated_at gets
	// updated_by, including logs, queues, relation tables and counters. Those
	// keep 0 (no user context), which the column contract already defines. The
	// loop also covers plugin tables and tables added later; it is a no-op once
	// both columns exist.
	sqlQuery("NewPluginRepositoryExecPgClass2"),
}

// retiredModuleStatements delete rows belonging to product modules that were
// removed from the code base.
//
// Historical migration files are baselined and not replayed, and the Postgres
// image only executes migrations/*.sql against an empty data directory, so
// deleting a seed file does nothing for databases that are already initialised.
// Running these on every boot is safe — once the rows are gone the statements
// match nothing.
//
// Every retired module must be listed here at removal time, and the block can be
// dropped once no deployment can still hold the old rows.
var retiredModuleStatements = []string{
	// AI 创作 (removed 2026-10-29). It was a frontend-only module: menu rows
	// only, no API endpoints and no permission codes.
	sqlQuery("NewPluginRepositoryDeleteSysRoleMenu"),
	sqlQuery("NewPluginRepositoryDeleteSysMenu"),
	// 接口管理 (removed 2026-10-29). Permission codes now live as button nodes
	// under the page they belong to, so the standalone page and its own
	// permission codes are gone.
	sqlQuery("NewPluginRepositoryDeleteSysRoleMenu2"),
	sqlQuery("NewPluginRepositoryDeleteSysMenu2"),
	// 我的账单 (removed 2026-11-27). Tenant-side billing page under 系统设置.
	// platform_invoices was retired earlier in this same block; subscription
	// and quota tables stay because plans/lifecycle still use them.
	sqlQuery("NewPluginRepositoryDeleteSysRoleMenu3"),
	sqlQuery("NewPluginRepositoryDeleteSysMenu3"),
	// 外部通知通道 (removed 2026-11-27). The plugin, its page and its generated
	// permission buttons are gone; the three notify_* tables are dropped above.
	sqlQuery("NewPluginRepositoryDeleteSysRoleMenu4"),
	sqlQuery("NewPluginRepositoryDeleteSysMenu4"),
	sqlQuery("NewPluginRepositoryDeleteSysPluginMigration"),
	sqlQuery("NewPluginRepositoryDeleteSysPlugin"),
	// 缓存管理 (removed 2026-11-29). The page and its API endpoints are gone;
	// only the menu row, its role grants and its translation remain in old DBs.
	// Permission buttons (system:cache:manage) are soft-deleted by the startup
	// route sync, so no explicit button cleanup is needed here.
	sqlQuery("NewPluginRepositoryDeleteSysRoleMenu5"),
	sqlQuery("NewPluginRepositoryDeleteSysMenu5"),
	// 平台人员 (removed 2026-12-03). The platform console is gated by the super
	// administrator flag alone now, so the staff directory, the membership flag
	// and the page are gone. The drops live here, not only in the migration,
	// because migrations never run against an existing data directory.
	sqlQuery("NewPluginRepositoryDeleteSysRoleMenu6"),
	sqlQuery("NewPluginRepositoryDeleteSysMenu6"),
	sqlQuery("NewPluginRepositoryDropSysPlatformOperator"),
	sqlQuery("NewPluginRepositoryAlterSysTenantMember10"),
	// 个人设置 (removed 2026-12-03). Profile, password and inbox are opened from
	// the header as fixed login-only routes — never from the sidebar — so the
	// directory, pages and any leftover permission buttons under them go.
	sqlQuery("NewPluginRepositoryWithSysMenu"),
	sqlQuery("NewPluginRepositoryWithSysMenu2"),
	sqlQuery("NewPluginRepositoryWithSysMenu3"),
	// 参数化邮件配置 (removed 2026-12-16). SMTP account fields now live in
	// sys_mail_config; bootstrap still seeds mail.smtp.* rows on every boot.
	sqlQuery("DeleteRetiredMailSmtpConfigs"),
	// Empty default mail account is no account: drop the seeded placeholder
	// row so an unconfigured deployment has no sys_mail_config data.
	sqlQuery("DeleteEmptyDefaultMailConfig"),
	// 邮件模板独立页面 (removed 2026-12-17). It is now a tab of 配置管理 next to
	// 邮件配置 (migrations/103); the permission buttons move under system_config.
	sqlQuery("RetireMailTemplatePageMenu"),
	// 社交用户 (removed 2026-12-23). Bindings now live in 用户管理's edit drawer;
	// the standalone page and its role grants go. The route sync retires the old
	// buttons (system:social-user:*) and the new system:user:social-unbind button
	// inherits their grants on first insert.
	sqlQuery("NewPluginRepositoryDeleteSysRoleMenu9"),
	sqlQuery("NewPluginRepositoryDeleteSysMenu8"),
}

// seedStatements are idempotent DML. They run after bootstrap, under the same
// advisory lock as everything else.
var seedStatements = []string{
	// Menu IA restructure (2026-11-28): 系统设置→系统管理, new 运维审计, fold
	// 消息中心 / 文件中心 / 安全审计 / 运维工具 children into those two roots.
	// Runs before the retired-page deletes below so children move first.
	sqlQuery("NewPluginRepositoryUpdateSysMenu7"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu8"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu9"),
	// Ensure 运维审计 exists with the full "operations" code and routes
	// (fresh installs seed it as id 50 / code operations; upgrades rename the
	// former 安全审计 directory or the "ops" abbreviation in place).
	sqlQuery("NewPluginRepositoryUpdateSysMenu10"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu11"),
	sqlQuery("NewPluginRepositoryInsertSysMenu9"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu12"),
	// Re-parent and re-path pages under 系统管理 / 运维审计.
	// 文件管理 belongs to 系统管理 (2026-12-03): it is tenant content, not an
	// operator tool, so it sits next to 通知公告 and 参数配置.
	sqlQuery("NewPluginRepositoryUpdateSysMenu13"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu14"),
	// Platform console pages (2026-12-04). These are ordinary Permission
	// routes, so re-parenting alone would give tenants a half-empty 平台管理
	// folder; the plan/role grants are removed below and in migration 069.
	sqlQuery("NewPluginRepositoryUpdateSysMenu16"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu17"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu18"),
	// 组织权限 was folded into 系统管理; retire the empty directory and land
	// the merged directory on its first page.
	// 用户管理 is a platform-console page (2026-12-04, migration 071). Its
	// routes are ordinary Permission routes, so the plan/role grants are
	// removed below alongside the re-parent.
	sqlQuery("NewPluginRepositoryUpdateSysMenu19"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu20"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu21"),
	sqlQuery("NewPluginRepositoryDeleteSysRoleMenu7"),
	sqlQuery("NewPluginRepositoryDeleteSysPlanMenu"),
	// PermissionCodes reads button rows, not pages: revoke the whole subtree
	// or tenant roles keep calling these APIs after the page disappears.
	sqlQuery("NewPluginRepositoryWithSysMenu4"),
	sqlQuery("NewPluginRepositoryWithSysMenu5"),
	sqlQuery("NewPluginRepositoryWithSysMenu6"),
	sqlQuery("NewPluginRepositoryWithSysMenu7"),
	sqlQuery("NewPluginRepositoryWithSysMenu8"),
	sqlQuery("NewPluginRepositoryWithSysMenu9"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu22"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu23"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu24"),
	// 定时任务 and its execution log are platform tools (2026-12-04). The
	// plan/role cleanup below keeps them out of the tenant sidebar.
	sqlQuery("NewPluginRepositoryUpdateSysMenu25"),
	sqlQuery("NewPluginRepositoryUpdateSysMenu26"),
	sqlQuery("NewPluginRepositoryInsertSysRoleMenu5"),
	// Drop retired top-level directories and pages after children have moved.
	sqlQuery("NewPluginRepositoryDeleteSysRoleMenu8"),
	sqlQuery("NewPluginRepositoryDeleteSysMenu7"),
	// 成员管理 is re-parented once, in the membership seed above. 组织权限 was
	// retired in 069; do not reintroduce a competing UPDATE here — one menu,
	// one owner.

	// Seeded system dictionaries (migrations/001_system_init.sql seeds the same
	// rows with explicit ids on a fresh data directory; databases initialised
	// before the seed existed get them here instead). Explicit ids are avoided
	// in this path on purpose: a database that predates the seed may already
	// hold admin-created dictionary rows at those ids. The catalog is global,
	// so there is one type per code for every tenant.
	sqlQuery("NewPluginRepositoryInsertSysDictType"),
	sqlQuery("NewPluginRepositoryInsertSysDictItem"),
	// Databases seeded before 080 still carry the old "未知" label. Keep the
	// code (`unknown`) so the code→gender mapping stays stable, only fix the
	// presentation label. Operators who edited it deliberately are left alone.
	sqlQuery("NewPluginRepositoryUpdateSysDictItem2"),
	// ---------------------------------------------------------------------
	// 055_plan_menus_subscription_constraints
	// ---------------------------------------------------------------------
	// A plan owns its menus, a seat limit and a storage limit. The menu set is
	// the tenant's upper bound, read on every request so a catalogue edit takes
	// effect for existing tenants without a manual upgrade.
	sqlQuery("NewPluginRepositoryCreateSysPlanMenu"),
	sqlQuery("NewPluginRepositoryAlterSysPlanMenu"),
	sqlQuery("NewPluginRepositoryExecPgConstraint"),
	sqlQuery("NewPluginRepositoryCreateIdxPlanMenuMenu"),
	// The free plan keeps the pages the tenant_admin role had hard coded, so no
	// live tenant loses access when this table replaces that list.
	sqlQuery("NewPluginRepositoryInsertSysPlanMenu"),
	sqlQuery("NewPluginRepositoryInsertSysPlanEntitlement2"),
	// Quota rows were never written for tenants provisioned before this
	// existed, which silently disabled both limits.
	sqlQuery("NewPluginRepositoryInsertSysTenantQuota"),
	sqlQuery("NewPluginRepositoryUpdateSysTenantQuota3"),
	// Seats: the member count is the source of truth. Runs after the quota
	// rows above so a freshly materialised row starts aligned.
	sqlQuery("NewPluginRepositoryUpdateSysTenantQuota4"),
	sqlQuery("NewPluginRepositoryExecPgConstraint2"),

	// ---------------------------------------------------------------------
	// 056_login_log_tenant
	// ---------------------------------------------------------------------
	// A login attempt belongs to a tenant. tenant_id 0 is "unattributed": the
	// username matched no account, so no tenant can own the row. Deliberately
	// no app_fill_tenant_id trigger — login runs before a tenant session
	// exists, and an explicit 0 must not be mistaken for "fill me in".
	sqlQuery("NewPluginRepositoryAlterSysLoginLog"),
	sqlQuery("NewPluginRepositoryUpdateSysLoginLog"),
	sqlQuery("NewPluginRepositoryUpdateSysLoginLog2"),
	sqlQuery("NewPluginRepositoryCreateIdxLoginLogTenantCreated2"),
	sqlQuery("NewPluginRepositoryAlterSysLoginLog2"),
	sqlQuery("NewPluginRepositoryAlterSysLoginLog3"),
	sqlQuery("NewPluginRepositoryDrop11"),
	sqlQuery("NewPluginRepositoryCreate5"),

	// ---------------------------------------------------------------------
	// Menu scope retired (2026-12-03)
	// ---------------------------------------------------------------------
	// A plan may bind any live menu, so the scope column, its check, the
	// effective-scope helper and the plan-menu trigger are all gone. Every
	// statement is idempotent: after the first boot it matches nothing.
	sqlQuery("NewPluginRepositoryDrop12"),
	sqlQuery("NewPluginRepositoryDropAppCheckPlanMenuScope"),
	sqlQuery("NewPluginRepositoryDropAppMenuEffectiveScope"),
	sqlQuery("NewPluginRepositoryAlterSysMenu13"),
	sqlQuery("NewPluginRepositoryAlterSysMenu14"),

	// Mail templates (100): catalogue seed only. The page moved into 配置管理
	// (2026-12-17, migrations/103); its old page-row seed statements were
	// removed so the retired-module cleanup above is not undone on every boot.
	sqlQuery("NewPluginRepositoryInsertSysMailTemplate"),
	// 邮件配置测试 (mail_config_test) and its test-email endpoints were removed;
	// drop the stale catalogue row on existing databases.
	sqlQuery("DeleteRetiredMailConfigTestTemplate"),

	// Config management tabs as hidden pages (2026-12-17, migrations/104).
	// Keeps each tab's permission buttons grouped under its own page in the
	// menu / grant tree without adding anything to the sidebar.
	sqlQuery("NewPluginRepositoryInsertSysMenuConfigTabs"),
	sqlQuery("NewPluginRepositoryUpdateSysMenuConfigTabButtons"),

	// 绑定日志 page under 运维审计 (operations), with its query button. The
	// standalone 社交用户 page was retired: bindings live in 用户管理 now.
	sqlQuery("UpdateSysConfigOAuthMenuName"),
	sqlQuery("UpdateSysConfigOAuthButtonNames"),
	sqlQuery("InsertSocialBindLogMenu"),
	sqlQuery("InsertSocialBindLogMenuButton"),
	sqlQuery("UpdateSocialBindLogMenuNames"),
	sqlQuery("UpdateSocialBindLogButtonNames"),

	// migrations/001_system_init.sql seeds rows with EXPLICIT ids, which leaves
	// the owning sequence at its initial value. The first row created through
	// the UI then asks for id 1 again and dies with
	// `duplicate key value violates unique constraint "sys_x_pkey"` — the
	// reason "delete a record, then create another one" appeared to fail on
	// almost every table.
	//
	// This used to be a single setval() for sys_menu only, so every other table
	// stayed broken until someone happened to trigger (and absorb) its
	// collision. Walking every serial id column instead means a table added
	// later cannot be forgotten. GREATEST keeps each sequence monotonic, so the
	// whole block is a no-op once the values line up and is safe on every boot.
	sqlQuery("NewPluginRepositoryExecPgClass3"),
}

// withRLSBypass runs fn on one pooled connection with app.rls_bypass=on.
//
// migrations/013_multitenant.sql turns FORCE ROW LEVEL SECURITY on. The table
// owner does not skip it, so bootstrap must SET app.rls_bypass=on. The setting
// is cleared before the connection goes back to the pool. BeginTx also copies
// ctxkey.RLSBypass into the transaction; statements that use the pool directly
// need this helper.
func (r *PluginRepository) withRLSBypass(ctx context.Context, fn func(context.Context, *sql.Conn) error) error {
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, sqlQuery("withRLSBypassSelect")); err != nil {
		return err
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), sqlQuery("withRLSBypassSelect2"))
	}()
	return fn(ctx, conn)
}

// Bootstrap creates the plugin tables/columns if they are missing.
// The context is marked to bypass row-level tenant filters: schema repair
// has to see every tenant, and BeginTx copies that flag into the transaction.
func (r *PluginRepository) Bootstrap(ctx context.Context) error {
	ctx = ctxkey.WithRLSBypass(ctx, true)
	if err := r.withRLSBypass(ctx, func(ctx context.Context, conn *sql.Conn) error {
		if err := r.applyCoreMigrations(ctx, conn); err != nil {
			return err
		}
		for _, statement := range bootstrapStatements {
			if _, err := conn.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		if err := assertSchemaConstraints(ctx, conn); err != nil {
			return err
		}
		warnIfRLSBypassed(ctx, conn)
		return nil
	}); err != nil {
		return fmt.Errorf("bootstrap plugin schema: %w", err)
	}
	return r.migrateLegacyAPIPermissions(ctx)
}

// warnIfRLSBypassed reports the runtime role when row-level security cannot
// apply to it. FORCE ROW LEVEL SECURITY binds the table owner, but a SUPERUSER
// or BYPASSRLS role ignores every policy — which is exactly the role the
// docker image creates from POSTGRES_USER. Connecting the API with it turns
// tenant isolation into decoration, so the start says so out loud instead of
// leaving it to be discovered as a data leak.
func warnIfRLSBypassed(ctx context.Context, conn *sql.Conn) {
	var role string
	var superuser, bypassRLS bool
	err := conn.QueryRowContext(ctx,
		sqlQuery("warnIfRLSBypassedSelectPgRoles"),
	).Scan(&role, &superuser, &bypassRLS)
	if err != nil {
		return
	}
	if superuser || bypassRLS {
		fmt.Printf("WARNING: database role %q is SUPERUSER/BYPASSRLS — row-level security is NOT enforced; "+
			"connect the API as a dedicated NOSUPERUSER NOBYPASSRLS role\n", role)
	}
}

// requiredConstraints are the tenant-composite foreign keys that make a
// cross-tenant reference impossible to store. They used to live only in
// migrations/016. Historical files are baselined rather than replayed, so a
// rebuilt database can still miss them. Bootstrap creates them every start;
// this check is what turns a regression in that list into a failed start
// instead of a quiet integrity hole.
var requiredConstraints = []string{
	"fk_user_role_role_tenant",
	"fk_user_position_position_tenant",
	"fk_role_department_department_tenant",
	"fk_dict_item_type",
	"fk_file_reference_file_tenant",
	"fk_notice_read_notice_tenant",
	"fk_job_log_job",
	"fk_subscription_tenant",
	"fk_subscription_plan",
	"fk_plan_menu_plan",
	"fk_plan_menu_menu",
}

func assertSchemaConstraints(ctx context.Context, conn *sql.Conn) error {
	rows, err := conn.QueryContext(ctx, sqlQuery("assertSchemaConstraintsSelectPgConstraint"))
	if err != nil {
		return fmt.Errorf("assert schema constraints: %w", err)
	}
	defer rows.Close()
	found := make(map[string]struct{}, len(requiredConstraints))
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		found[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var missing []string
	for _, name := range requiredConstraints {
		if _, ok := found[name]; !ok {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("bootstrap plugin schema: missing foreign keys %v", missing)
	}
	return nil
}

// legacyAPIMigrationStatements convert the old dedicated permission tables into
// menu buttons and then drop them.
//
// The grant rows are the only data that cannot be re-derived, so they are copied
// first: sys_role_api_permission becomes sys_role_menu pointing at the matching
// button. parent_id starts at 0 and is corrected by SyncPermissionMenus, which
// runs after every plugin migration has created its pages.
var legacyAPIMigrationStatements = []string{
	sqlQuery("assertSchemaConstraintsInsertSysMenu"),
	sqlQuery("assertSchemaConstraintsInsertSysRoleMenu"),
	// Dependents first: the join table, then the grant table, then the catalog.
	sqlQuery("assertSchemaConstraintsDropSysMenuApiPermission"),
	sqlQuery("assertSchemaConstraintsDropSysRoleApiPermission"),
	sqlQuery("assertSchemaConstraintsDropSysApiPermission"),
}

// migrateLegacyAPIPermissions is a one-shot upgrade path from the separate
// "API permission" model to permission buttons.
//
// The guard is the presence of the legacy table, so the block is a no-op on
// every boot after the first. PostgreSQL runs DDL transactionally: a crash
// rolls back the backfill and the drops together, never leaving a database with
// the tables gone and the grants lost.
//
// The backfill copies every legacy code, including codes of modules that have
// since been deleted (接口管理 itself). Seed runs right after Bootstrap and its
// retiredModuleStatements delete exactly those rows again, so the net result is
// "grants for permissions that still exist survive, the rest disappear".
func (r *PluginRepository) migrateLegacyAPIPermissions(ctx context.Context) error {
	var legacy bool
	if err := r.db.QueryRowContext(ctx,
		sqlQuery("migrateLegacyAPIPermissionsSelect")).Scan(&legacy); err != nil {
		return fmt.Errorf("check legacy permission table: %w", err)
	}
	if !legacy {
		return nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, statement := range legacyAPIMigrationStatements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrate legacy api permissions: %w", err)
		}
	}
	return tx.Commit()
}

// Seed installs the plugin-center permission codes and menu row, then repairs
// the menu sequence. Every statement is idempotent.
//
// Retired-module cleanup runs first so a removed module's menu rows cannot
// outlive the code that rendered them.
func (r *PluginRepository) Seed(ctx context.Context) error {
	ctx = ctxkey.WithRLSBypass(ctx, true)
	return r.withRLSBypass(ctx, func(ctx context.Context, conn *sql.Conn) error {
		for _, statement := range retiredModuleStatements {
			if _, err := conn.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("retire removed module: %w", err)
			}
		}
		q := sqlcstore.New(conn)
		if err := q.SeedPluginMenu(ctx); err != nil {
			return fmt.Errorf("seed plugin menu: %w", err)
		}
		if err := q.SeedPluginRoleMenu(ctx); err != nil {
			return fmt.Errorf("grant plugin menu to role 1: %w", err)
		}
		for _, statement := range seedStatements {
			if _, err := conn.ExecContext(ctx, statement); err != nil {
				return fmt.Errorf("repair id sequences: %w", err)
			}
		}
		return nil
	})
}

// SyncCatalog upserts one row per compiled-in plugin.
//
// A newly inserted non-builtin plugin starts disabled (ship dark): its
// migrations only run when an administrator enables it. Builtins are forced
// enabled so the platform can never be switched off. An existing row keeps the
// administrator's choice.
func (r *PluginRepository) SyncCatalog(ctx context.Context, entries []PluginCatalogEntry) error {
	for _, entry := range entries {
		if err := r.queries.UpsertPlugin(ctx, sqlcstore.UpsertPluginParams{
			PluginID:    entry.ID,
			Name:        entry.Name,
			Version:     entry.Version,
			Description: entry.Description,
			IsBuiltin:   entry.Builtin,
		}); err != nil {
			return fmt.Errorf("sync plugin %q: %w", entry.ID, err)
		}
	}
	return nil
}

// SyncAuditCatalog replaces plugin-owned catalogue rows and upserts the core
// rows in one transaction, so the database CHECK accepts exactly the codes the
// running binary validates. Called during startup after core migrations.
func (r *PluginRepository) SyncAuditCatalog(ctx context.Context, entries []AuditCatalogEntry) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, sqlQuery("SyncAuditCatalogDeletePluginRows")); err != nil {
		return fmt.Errorf("clear plugin audit catalog: %w", err)
	}
	for _, e := range entries {
		if _, err := tx.ExecContext(ctx, sqlQuery("SyncAuditCatalogUpsert"),
			e.Kind, e.Code, e.LabelZH, e.LabelEN, e.OwnerPlugin); err != nil {
			return fmt.Errorf("sync audit catalog %s %q: %w", e.Kind, e.Code, err)
		}
	}
	return tx.Commit()
}

// SyncTenantSettings aligns sys_config with the compiled plugins' declarative
// tenant settings. The batch may cover all plugins (startup) or one plugin
// (install/enable); stale keys and their tenant overrides are removed only for
// the plugin IDs present in the batch, so other plugins are never touched.
//
// Existing values are preserved on upsert: a plugin declaring a legacy core
// key adopts its metadata without wiping its platform value or any tenant
// override. Owner conflicts fail loudly rather than hijacking another plugin's
// or the core's key.
func (r *PluginRepository) SyncTenantSettings(ctx context.Context, plugins []string, entries []TenantSettingEntry) error {
	ctx = pluginMigrationCtx(ctx)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	owners := make(map[string]map[string]bool, len(plugins))
	for _, pluginID := range plugins {
		if !pluginIDPattern.MatchString(pluginID) {
			return fmt.Errorf("sync tenant settings: invalid plugin id %q", pluginID)
		}
		owners[pluginID] = make(map[string]bool)
	}
	for _, e := range entries {
		if !pluginIDPattern.MatchString(e.OwnerPlugin) {
			return fmt.Errorf("sync tenant settings: invalid plugin id %q", e.OwnerPlugin)
		}
		var currentOwner string
		err := tx.QueryRowContext(ctx, sqlQuery("SyncTenantSettingsOwner"), e.Key).Scan(&currentOwner)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		// A core key may be adopted by its owning plugin (like notice taking
		// over notice.revokeWindowMinutes); another plugin's key is off-limits.
		if err == nil && currentOwner != "<core>" && currentOwner != e.OwnerPlugin {
			return fmt.Errorf("sync tenant settings: key %q owned by %q, cannot be declared by %q",
				e.Key, currentOwner, e.OwnerPlugin)
		}
		meta, err := json.Marshal(pluginSettingMeta{
			Required: e.Required, Min: e.Min, Max: e.Max,
			GroupLabel: e.GroupLabel, Name: e.Name, Remark: e.Remark,
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, sqlQuery("SyncTenantSettingsUpsert"),
			e.Group, e.Key, e.Name.ZH, e.ValueType, e.DefaultValue, e.DefaultValue,
			e.Remark.ZH, e.OwnerPlugin, string(meta)); err != nil {
			return fmt.Errorf("sync tenant setting %q: %w", e.Key, err)
		}
		if owners[e.OwnerPlugin] == nil {
			owners[e.OwnerPlugin] = make(map[string]bool)
		}
		owners[e.OwnerPlugin][e.Key] = true
	}
	for owner, keep := range owners {
		keys := make([]string, 0, len(keep))
		for key := range keep {
			keys = append(keys, key)
		}
		if _, err := tx.ExecContext(ctx, sqlQuery("SyncTenantSettingsDeleteOverrides"), owner, pq.Array(keys)); err != nil {
			return fmt.Errorf("prune tenant overrides for %q: %w", owner, err)
		}
		if _, err := tx.ExecContext(ctx, sqlQuery("SyncTenantSettingsDeleteStale"), owner, pq.Array(keys)); err != nil {
			return fmt.Errorf("prune tenant settings for %q: %w", owner, err)
		}
	}
	return tx.Commit()
}

// ListPlugins returns every persisted plugin row ordered by ID.
func (r *PluginRepository) ListPlugins(ctx context.Context) ([]PluginRecord, error) {
	rows, err := r.queries.ListPlugins(ctx)
	if err != nil {
		return nil, err
	}
	records := make([]PluginRecord, 0, len(rows))
	for _, row := range rows {
		records = append(records, PluginRecord{
			ID:          row.PluginID,
			Name:        row.Name,
			Version:     row.Version,
			Description: row.Description,
			Builtin:     row.IsBuiltin,
			Enabled:     row.Enabled,
			LastError:   row.LastError,
			EnabledAt:   row.EnabledAt.Time,
			InstalledAt: row.InstalledAt.Time,
			UpdatedAt:   row.UpdatedAt,
		})
	}
	return records, nil
}

// MarkPluginInstalled stamps installed_at without flipping enabled.
func (r *PluginRepository) MarkPluginInstalled(ctx context.Context, pluginID string) (bool, error) {
	affected, err := r.queries.MarkPluginInstalled(ctx, sqlcstore.MarkPluginInstalledParams{
		PluginID: pluginID, UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// SetPluginEnabled flips the flag. It reports false when no row was updated,
// which happens for an unknown plugin or for a builtin (the SQL excludes
// builtins as defense in depth).
func (r *PluginRepository) SetPluginEnabled(ctx context.Context, pluginID string, enabled bool) (bool, error) {
	var (
		affected int64
		err      error
	)
	if enabled {
		affected, err = r.queries.EnablePlugin(ctx, sqlcstore.EnablePluginParams{
			PluginID: pluginID, UpdatedBy: actorID(ctx),
		})
	} else {
		affected, err = r.queries.DisablePlugin(ctx, sqlcstore.DisablePluginParams{
			PluginID: pluginID, UpdatedBy: actorID(ctx),
		})
	}
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// UninstallPlugin removes a plugin completely.
//
// Everything runs in one transaction, so a failure leaves the plugin exactly as
// it was. Order matters only for foreign keys: grants before menus, and the
// tables before the catalog row that names them.
//
// Table names are interpolated (SQL cannot bind identifiers), so they are
// validated against a strict identifier pattern first. A plugin that declares
// no tables is still uninstallable: it just has menus and migrations.
func (r *PluginRepository) UninstallPlugin(ctx context.Context, pluginID string, dropTables []string) error {
	if !pluginIDPattern.MatchString(pluginID) {
		return fmt.Errorf("uninstall plugin: invalid plugin id %q", pluginID)
	}
	for _, table := range dropTables {
		if !tableNamePattern.MatchString(table) {
			return fmt.Errorf("uninstall plugin %q: invalid table name %q", pluginID, table)
		}
	}

	// Same reason as ApplyMigration: drop tables and clear the catalog on the
	// schema-owner connection, not on the request's application-role transaction.
	ctx = pluginMigrationCtx(ctx)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, table := range dropTables {
		// No CASCADE: a table still referenced by another plugin's foreign key
		// must fail loudly instead of silently dragging data along.
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(sqlQuery("UninstallPluginDropTable"), table)); err != nil {
			return fmt.Errorf("uninstall plugin %q: drop table %s: %w", pluginID, table, err)
		}
	}
	statements := []struct {
		sql  string
		args []any
	}{
		{sqlQuery("UninstallPluginDeleteTenantOverrides"), []any{pluginID}},
		{sqlQuery("UninstallPluginDeleteSysConfig"), []any{pluginID}},
		{sqlQuery("UninstallPluginDeleteSysPluginMigration"), []any{pluginID}},
		{sqlQuery("UninstallPluginDeleteSysRoleMenu"), []any{pluginID}},
		{sqlQuery("UninstallPluginDeleteSysMenu"), []any{pluginID}},
		{sqlQuery("UninstallPluginDeleteSysPlugin"), []any{pluginID}},
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement.sql, statement.args...); err != nil {
			return fmt.Errorf("uninstall plugin %q: %w", pluginID, err)
		}
	}
	return tx.Commit()
}

// SetPluginError records why a plugin is not running.
func (r *PluginRepository) SetPluginError(ctx context.Context, pluginID, message string) error {
	if len(message) > maxLastErrorLen {
		message = message[:maxLastErrorLen]
	}
	return r.queries.SetPluginError(ctx, sqlcstore.SetPluginErrorParams{
		PluginID:  pluginID,
		LastError: message,
	})
}

// AppliedMigrations returns version → checksum for one plugin.
func (r *PluginRepository) AppliedMigrations(ctx context.Context, pluginID string) (map[string]string, error) {
	rows, err := r.queries.ListPluginMigrations(ctx, pluginID)
	if err != nil {
		return nil, err
	}
	applied := make(map[string]string, len(rows))
	for _, row := range rows {
		applied[row.Version] = row.Checksum
	}
	return applied, nil
}

// AppliedMigrationsAll returns every plugin's applied versions in one query.
func (r *PluginRepository) AppliedMigrationsAll(ctx context.Context) (map[string]map[string]bool, error) {
	rows, err := r.queries.ListAllPluginMigrations(ctx)
	if err != nil {
		return nil, err
	}
	applied := make(map[string]map[string]bool)
	for _, row := range rows {
		perPlugin, ok := applied[row.PluginID]
		if !ok {
			perPlugin = make(map[string]bool)
			applied[row.PluginID] = perPlugin
		}
		perPlugin[row.Version] = true
	}
	return applied, nil
}

// pluginMigrationCtx is the session every plugin migration file runs under.
//
// Plugin SQL is schema work, not a tenant request: it must see every row
// (RLS bypass) and must have a real tenant for legacy seeds that INSERT into
// tenant-scoped tables without naming tenant_id (app_fill_tenant_id refuses
// tenant 0). Tenant 1 matches RunStartup / SeedPluginRoleMenu.
//
// The caller's transaction is dropped first. Install/Enable are HTTP-triggered,
// and tenantHook has already opened a transaction on the application role for
// that request; *DB.BeginTx would otherwise open a savepoint on it and run the
// DDL as dragz_app, which has no CREATE on schema public (SQLSTATE 42501).
func pluginMigrationCtx(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = ctxkey.WithoutTx(ctx)
	return ctxkey.WithTenantID(ctxkey.WithRLSBypass(ctx, true), 1)
}

// ApplyMigration runs one migration file and records it in the SAME
// transaction, so the presence of the bookkeeping row means "committed".
//
// The SQL is executed with no bind parameters, which makes pgx use the simple
// protocol and therefore accept multiple statements per file. Migration files
// must not contain $1-style placeholders.
func (r *PluginRepository) ApplyMigration(ctx context.Context, pluginID, version, name, checksum, script string) error {
	ctx = pluginMigrationCtx(ctx)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, script); err != nil {
		return fmt.Errorf("execute migration %s/%s: %w", pluginID, version, err)
	}
	if err := r.queries.WithTx(tx.Tx).RecordPluginMigration(ctx, sqlcstore.RecordPluginMigrationParams{
		PluginID: pluginID,
		Version:  version,
		Name:     name,
		Checksum: checksum,
	}); err != nil {
		return fmt.Errorf("record migration %s/%s: %w", pluginID, version, err)
	}
	return tx.Commit()
}

// AcquireMigrationLock takes the session-level advisory lock and returns the
// release function. Session level (not transaction level) because each
// migration file commits on its own; PostgreSQL drops the lock automatically
// if the process dies, because the dedicated connection closes.
func (r *PluginRepository) AcquireMigrationLock(ctx context.Context, timeout time.Duration) (func(), error) {
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire migration lock connection: %w", err)
	}

	deadline := time.Now().Add(timeout)
	for {
		var acquired bool
		if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", migrationLockKey).Scan(&acquired); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("try migration lock: %w", err)
		}
		if acquired {
			return func() {
				// context.Background: the lock must be released even when the
				// request that took it has already been cancelled.
				_, _ = conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockKey)
				_ = conn.Close()
			}, nil
		}
		if time.Now().After(deadline) {
			_ = conn.Close()
			return nil, ErrMigrationBusy
		}
		select {
		case <-ctx.Done():
			_ = conn.Close()
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// CountPluginMigrations is used by diagnostics/tests.
func (r *PluginRepository) CountPluginMigrations(ctx context.Context) (int64, error) {
	return r.queries.CountPluginMigrations(ctx)
}
