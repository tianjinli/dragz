package store

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"time"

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
	`DO $$
BEGIN
  IF to_regclass('sys_job_log') IS NOT NULL
     AND to_regclass('sys_scheduled_job_log') IS NULL THEN
    ALTER TABLE sys_job_log RENAME TO sys_scheduled_job_log;
  END IF;
END $$`,

	// Migrations 043/044: drop the source hash and name the record by `code`.
	// Placed first because the cleanup/seed statements below already address
	// the final column; an older database would otherwise fail on `code`.
	`ALTER TABLE sys_translation DROP COLUMN IF EXISTS source_hash`,
	`DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_translation'
      AND column_name = 'entity_key'
  ) THEN
    ALTER TABLE sys_translation ALTER COLUMN entity_key TYPE VARCHAR(255);
    ALTER TABLE sys_translation RENAME COLUMN entity_key TO "key";
  END IF;
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_translation'
      AND column_name = 'key'
  ) THEN
    ALTER TABLE sys_translation RENAME COLUMN "key" TO code;
  END IF;
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_translation'
      AND column_name = 'code'
      AND (data_type <> 'character varying'
           OR character_maximum_length IS DISTINCT FROM 255)
  ) THEN
    ALTER TABLE sys_translation ALTER COLUMN code TYPE VARCHAR(255);
  END IF;
END $$`,

	// Column rename from migrations/026_rename_description_to_remark.sql, repeated
	// here and placed first because bootstrap runs on every start while migrations
	// only run against an empty volume: an existing database would otherwise still
	// have description when the seeds below reference remark.
	`DO $$
DECLARE
  target RECORD;
BEGIN
  FOR target IN
    SELECT * FROM (VALUES ('sys_department'), ('sys_config'), ('sys_plan')) AS t(table_name)
  LOOP
    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = current_schema() AND table_name::text = target.table_name
                 AND column_name = 'description') THEN
      IF EXISTS (SELECT 1 FROM information_schema.columns
                 WHERE table_schema = current_schema() AND table_name::text = target.table_name
                   AND column_name = 'remark') THEN
        EXECUTE format('UPDATE %I SET remark = description WHERE remark = %L AND description <> %L',
                       target.table_name, '', '');
        EXECUTE format('ALTER TABLE %I DROP COLUMN description', target.table_name);
      ELSE
        EXECUTE format('ALTER TABLE %I RENAME COLUMN description TO remark', target.table_name);
      END IF;
    END IF;
  END LOOP;
END $$`,
	// Boolean conversion from migrations/027_is_columns_to_boolean.sql, also
	// repeated here for databases that never ran the file. The partial index
	// depends on is_default in its predicate and must be dropped first; it is
	// recreated below once every flag has become BOOLEAN.
	`DROP INDEX IF EXISTS uk_dict_item_default`,
	`DO $$
DECLARE
  target RECORD;
  current_type TEXT;
BEGIN
  FOR target IN
    SELECT *
    FROM (VALUES
      ('sys_user', 'is_super_admin'),
      ('sys_role', 'is_system'),
      ('sys_dict_type', 'is_system'),
      ('sys_dict_item', 'is_default'),
      ('sys_config', 'is_secret'),
      ('sys_config', 'is_readonly'),
      ('sys_storage_config', 'is_default'),
      ('sys_notice', 'is_pinned'),
      ('sys_login_log', 'is_suspicious'),
      ('sys_tenant_domain', 'is_primary'),
      ('sys_tenant_member', 'is_tenant_admin'),
      ('sys_tenant_invite', 'is_tenant_admin')
    ) AS t(table_name, column_name)
  LOOP
    SELECT data_type INTO current_type
    FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name::text = target.table_name
      AND column_name = target.column_name;

    EXECUTE format('ALTER TABLE %I DROP CONSTRAINT IF EXISTS %I',
                   target.table_name, 'ck_' || target.table_name || '_' || target.column_name);

    IF current_type = 'smallint' THEN
      -- The old DEFAULT 0 cannot be cast implicitly to boolean.
      EXECUTE format('ALTER TABLE %I ALTER COLUMN %I DROP DEFAULT',
                     target.table_name, target.column_name);
      EXECUTE format('ALTER TABLE %I ALTER COLUMN %I TYPE BOOLEAN USING %I <> 0',
                     target.table_name, target.column_name, target.column_name);
    END IF;

    IF current_type IS NOT NULL THEN
      EXECUTE format('ALTER TABLE %I ALTER COLUMN %I SET DEFAULT FALSE',
                     target.table_name, target.column_name);
    END IF;
  END LOOP;
END $$`,
	// Enable/disable and flag boolean conversion from migrations/093_enabled_boolean.sql,
	// repeated here for databases that never ran the file.
	`DROP INDEX IF EXISTS idx_storage_default`,
	// idx_outbox_claimed carries the predicate `status = 3`, which cannot be
	// rewritten when status becomes VARCHAR. Recreated below.
	`DROP INDEX IF EXISTS idx_outbox_claimed`,
	`DO $$
DECLARE
  target RECORD;
  has_status BOOLEAN;
  has_enabled BOOLEAN;
  enabled_type TEXT;
BEGIN
  FOR target IN
    SELECT *
    FROM (VALUES
      ('sys_department', TRUE),
      ('sys_position', TRUE),
      ('sys_user', TRUE),
      ('sys_role', TRUE),
      ('sys_menu', TRUE),
      ('sys_dict_type', TRUE),
      ('sys_dict_item', TRUE),
      ('sys_auth_provider', FALSE),
      ('sys_storage_config', TRUE),
      ('sys_scheduled_job', FALSE),
      ('sys_tenant', TRUE),
      ('sys_tenant_member', TRUE),
      ('sys_plan', TRUE)
    ) AS t(table_name, default_true)
  LOOP
    SELECT EXISTS (
      SELECT 1 FROM information_schema.columns
      WHERE table_schema = current_schema()
        AND table_name::text = target.table_name
        AND column_name = 'status'
    ) INTO has_status;

    SELECT EXISTS (
      SELECT 1 FROM information_schema.columns
      WHERE table_schema = current_schema()
        AND table_name::text = target.table_name
        AND column_name = 'enabled'
    ) INTO has_enabled;

    SELECT data_type INTO enabled_type
    FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name::text = target.table_name
      AND column_name = 'enabled';

    EXECUTE format('ALTER TABLE %I DROP CONSTRAINT IF EXISTS %I',
                   target.table_name, 'ck_' || target.table_name || '_status');

    IF has_enabled AND enabled_type = 'boolean' THEN
      IF has_status THEN
        EXECUTE format(
          'UPDATE %I SET enabled = (status <> 0) WHERE enabled IS DISTINCT FROM (status <> 0)',
          target.table_name
        );
        EXECUTE format('ALTER TABLE %I DROP COLUMN status', target.table_name);
      END IF;
      CONTINUE;
    END IF;

    IF has_status AND NOT has_enabled THEN
      EXECUTE format('ALTER TABLE %I RENAME COLUMN status TO enabled', target.table_name);
      -- status no longer exists after the rename; skip the merge branch.
      has_status := FALSE;
      has_enabled := TRUE;
      enabled_type := 'smallint';
    END IF;

    IF has_status AND has_enabled AND enabled_type = 'smallint' THEN
      EXECUTE format(
        'UPDATE %I SET enabled = (status <> 0) WHERE enabled IS DISTINCT FROM (status <> 0)',
        target.table_name
      );
      EXECUTE format('ALTER TABLE %I DROP COLUMN status', target.table_name);
      has_status := FALSE;
    END IF;

    IF has_enabled AND enabled_type = 'smallint' THEN
      EXECUTE format('ALTER TABLE %I ALTER COLUMN enabled DROP DEFAULT', target.table_name);
      EXECUTE format(
        'ALTER TABLE %I ALTER COLUMN enabled TYPE BOOLEAN USING enabled <> 0',
        target.table_name
      );
      IF target.default_true THEN
        EXECUTE format('ALTER TABLE %I ALTER COLUMN enabled SET DEFAULT TRUE', target.table_name);
      ELSE
        EXECUTE format('ALTER TABLE %I ALTER COLUMN enabled SET DEFAULT FALSE', target.table_name);
      END IF;
    END IF;
  END LOOP;
END $$`,
	// Both names exist depending on whether 084_rename_job_log ran. Drop them
	// before the type change: `success = ANY(ARRAY[0,1])` is re-parsed against
	// BOOLEAN and fails with `boolean = integer`.
	`ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS ck_sys_scheduled_job_log_success`,
	`ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS ck_sys_job_log_success`,
	`DO $$
DECLARE
  target RECORD;
  current_type TEXT;
  default_literal TEXT;
BEGIN
  FOR target IN
    SELECT *
    FROM (VALUES
      ('sys_user', 'must_change_password', 'TRUE'),
      ('sys_menu', 'managed', 'FALSE'),
      ('sys_auth_provider', 'auto_register', 'FALSE'),
      ('sys_storage_config', 'use_https', 'TRUE'),
      ('sys_storage_config', 'private_access', 'TRUE'),
      ('sys_login_log', 'success', NULL),
      ('sys_operation_log', 'success', NULL),
      ('sys_scheduled_job_log', 'success', NULL)
    ) AS t(table_name, column_name, default_literal)
  LOOP
    SELECT data_type INTO current_type
    FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name::text = target.table_name
      AND column_name = target.column_name;

    EXECUTE format('ALTER TABLE %I DROP CONSTRAINT IF EXISTS %I',
                   target.table_name, 'ck_' || target.table_name || '_' || target.column_name);

    IF current_type = 'smallint' THEN
      EXECUTE format('ALTER TABLE %I ALTER COLUMN %I DROP DEFAULT',
                     target.table_name, target.column_name);
      EXECUTE format(
        'ALTER TABLE %I ALTER COLUMN %I TYPE BOOLEAN USING %I <> 0',
        target.table_name, target.column_name, target.column_name
      );
      IF target.default_literal IS NOT NULL THEN
        EXECUTE format('ALTER TABLE %I ALTER COLUMN %I SET DEFAULT %s',
                       target.table_name, target.column_name, target.default_literal);
      END IF;
    END IF;
  END LOOP;
END $$`,
	`DO $$
DECLARE
  current_type TEXT;
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM information_schema.tables
    WHERE table_schema = current_schema() AND table_name = 'sys_outbox'
  ) THEN
    RETURN;
  END IF;

  SELECT data_type INTO current_type
  FROM information_schema.columns
  WHERE table_schema = current_schema()
    AND table_name = 'sys_outbox'
    AND column_name = 'status';

  ALTER TABLE sys_outbox DROP CONSTRAINT IF EXISTS ck_sys_outbox_status;

  IF current_type = 'smallint' THEN
    EXECUTE 'ALTER TABLE sys_outbox ALTER COLUMN status DROP DEFAULT';
    EXECUTE $sql$
      ALTER TABLE sys_outbox ALTER COLUMN status TYPE VARCHAR(16) USING (
        CASE status
          WHEN 0 THEN 'pending'
          WHEN 1 THEN 'sent'
          WHEN 2 THEN 'dead'
          WHEN 3 THEN 'processing'
          ELSE 'pending'
        END
      )
    $sql$;
    EXECUTE $sql$
      ALTER TABLE sys_outbox ALTER COLUMN status SET DEFAULT 'pending'
    $sql$;
  END IF;

  SELECT data_type INTO current_type
  FROM information_schema.columns
  WHERE table_schema = current_schema()
    AND table_name = 'sys_outbox'
    AND column_name = 'status';

  IF current_type = 'character varying' THEN
    EXECUTE 'CREATE INDEX IF NOT EXISTS idx_outbox_claimed ON sys_outbox (claimed_at) WHERE status = ''processing''';
  END IF;
END $$`,
	`CREATE INDEX IF NOT EXISTS idx_storage_default ON sys_storage_config (is_default, enabled)`,
	// Data scope conversion from migrations/028_role_data_scope_smallint.sql,
	// repeated here for existing databases that never ran the file (migrations
	// only run on an empty volume). Without it data_scope stays VARCHAR while
	// sqlc scans it as int16 and every role query fails with code 500.
	`DO $$
DECLARE
  current_type TEXT;
BEGIN
  SELECT data_type INTO current_type
  FROM information_schema.columns
  WHERE table_schema = current_schema()
    AND table_name = 'sys_role'
    AND column_name = 'data_scope';

  IF current_type = 'character varying' THEN
    EXECUTE 'ALTER TABLE sys_role ALTER COLUMN data_scope DROP DEFAULT';
    EXECUTE 'ALTER TABLE sys_role ALTER COLUMN data_scope TYPE SMALLINT USING CASE data_scope '
         || 'WHEN ''all'' THEN 0 '
         || 'WHEN ''self'' THEN 1 '
         || 'WHEN ''department'' THEN 2 '
         || 'WHEN ''department_and_children'' THEN 3 '
         || 'WHEN ''custom'' THEN 4 '
         || 'ELSE 1 END';
  END IF;

  IF current_type IS NOT NULL THEN
    EXECUTE 'ALTER TABLE sys_role ALTER COLUMN data_scope SET DEFAULT 1';
  END IF;
END $$`,
	// A column default of 1 defeats app_fill_tenant_id: an INSERT that omits
	// tenant_id lands in tenant 1 even when the session belongs elsewhere.
	// Drop stale defaults on existing databases before the seeds below run.
	`DO $$
DECLARE
  target TEXT;
BEGIN
  FOREACH target IN ARRAY ARRAY[
    'sys_department', 'sys_position', 'sys_user_position', 'sys_role',
    'sys_user_role', 'sys_role_department', 'sys_role_menu',
    'sys_file', 'sys_file_reference', 'sys_notice',
    'sys_notice_read', 'sys_notification',
    'sys_operation_log', 'sys_outbox'
  ]
  LOOP
    IF EXISTS (
      SELECT 1 FROM information_schema.columns
      WHERE table_schema = current_schema()
        AND table_name = target AND column_name = 'tenant_id'
    ) THEN
      EXECUTE format('ALTER TABLE %I ALTER COLUMN tenant_id DROP DEFAULT', target);
    END IF;
  END LOOP;
END $$`,
	`CREATE TABLE IF NOT EXISTS sys_plugin (
  plugin_id VARCHAR(16) PRIMARY KEY,
  name VARCHAR(128) NOT NULL DEFAULT '',
  version VARCHAR(32) NOT NULL DEFAULT '',
  description VARCHAR(500) NOT NULL DEFAULT '',
  is_builtin BOOLEAN NOT NULL DEFAULT FALSE,
  enabled BOOLEAN NOT NULL DEFAULT FALSE,
  last_error TEXT NOT NULL DEFAULT '',
  enabled_at TIMESTAMPTZ NULL,
  installed_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,
	// Install marks a plugin without enabling it; older databases lack the column.
	`ALTER TABLE sys_plugin ADD COLUMN IF NOT EXISTS installed_at TIMESTAMPTZ NULL`,
	`CREATE TABLE IF NOT EXISTS sys_plugin_migration (
  plugin_id VARCHAR(16) NOT NULL,
  version VARCHAR(32) NOT NULL,
  name VARCHAR(128) NOT NULL DEFAULT '',
  checksum VARCHAR(64) NOT NULL,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (plugin_id, version)
)`,
	// '' = core menu (always visible). The default backfills existing rows
	// without a table rewrite on PG 11+.
	`ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS plugin_id VARCHAR(16) NOT NULL DEFAULT ''`,
	`CREATE INDEX IF NOT EXISTS idx_menu_plugin_id ON sys_menu (plugin_id)`,
	// Permission buttons carry the endpoint they guard. Owned by the startup
	// sync (see SyncPermissionMenus), never by the admin UI.
	`ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS method VARCHAR(16) NOT NULL DEFAULT ''`,
	`ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS path VARCHAR(255) NOT NULL DEFAULT ''`,
	// Dropped from the schema (see migrations/030): none of these was ever read
	// back as behaviour an administrator could control.
	`ALTER TABLE sys_menu DROP COLUMN IF EXISTS is_sensitive`,
	`ALTER TABLE sys_menu DROP COLUMN IF EXISTS external_url`,
	`ALTER TABLE sys_menu DROP COLUMN IF EXISTS affix_tab`,
	`ALTER TABLE sys_menu DROP COLUMN IF EXISTS keep_alive`,
	// Sidebar visibility came back in migrations/060. Keep the bootstrap
	// idempotent for databases that predate the migration; UPDATE is never
	// issued here so an administrator's choice survives restarts.
	`ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS visible BOOLEAN NOT NULL DEFAULT TRUE`,
	// 1 = the row belongs to the route-table sync. Existing rows start at 0 and
	// are flipped by the first sync, which is harmless: the sync only refuses to
	// retire rows it owns, and everything it owns is re-declared on every boot.
	`ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS managed BOOLEAN NOT NULL DEFAULT FALSE`,
	// Dead since permission codes moved to sys_menu.code: the column was never
	// populated by the seed and never read by any query.
	`ALTER TABLE sys_menu DROP COLUMN IF EXISTS permission`,
	// Dropped from the schema (see migrations/033): the external notification
	// channel plugin was retired. These run on every startup because migrations
	// only touch an empty PGDATA.
	`DROP TABLE IF EXISTS sys_user_notify_pref`,
	`DROP TABLE IF EXISTS notify_log`,
	`DROP TABLE IF EXISTS notify_template`,
	`DROP TABLE IF EXISTS notify_channel`,
	// Webhooks and API tokens were retired (see migrations/037). Migrations
	// only touch an empty PGDATA, so existing databases need the drop here.
	`DROP TABLE IF EXISTS sys_webhook`,
	`DROP TABLE IF EXISTS sys_api_token`,
	`DELETE FROM sys_config WHERE config_key = 'feature.apiToken.enabled'`,
	`DELETE FROM sys_plan_entitlement WHERE entitlement_key = 'feature.apiToken.enabled'`,
	// Feature switches retired (see migrations/088). Quota.* entitlements stay.
	`DELETE FROM sys_config WHERE config_key IN ('feature.notice.enabled', 'feature.fileUpload.enabled', 'feature.scheduler.enabled')`,
	`DELETE FROM sys_plan_entitlement WHERE entitlement_key IN ('feature.notice.enabled', 'feature.fileUpload.enabled', 'feature.scheduler.enabled')`,
	// Error logs were retired (see migrations/038). Existing databases need
	// the table dropped here because migrations only touch an empty PGDATA.
	`DROP TABLE IF EXISTS sys_error_log`,
	// The bootstrap administrator is global rather than department-scoped
	// (see migrations/039). The internal marker makes this a one-time repair,
	// so a department chosen later through the UI survives subsequent restarts.
	`DO $$
	BEGIN
	  IF NOT EXISTS (
	    SELECT 1 FROM sys_config
	    WHERE config_key = 'migration.039.admin_without_department'
	  ) THEN
	    UPDATE sys_tenant_member SET department_id = NULL, updated_at = NOW()
	    WHERE department_id IS NOT NULL
	      AND user_id IN (SELECT id FROM sys_user WHERE username = 'admin');
	    INSERT INTO sys_config (config_group, config_key, name, config_value, is_readonly)
	    VALUES ('internal', 'migration.039.admin_without_department', 'Admin department migration', 'done', TRUE);
	  END IF;
	END $$`,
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
	`DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_dict_type'
      AND column_name = 'tenant_id'
  ) THEN
    ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS fk_dict_item_type_tenant;
    -- These keys exist as constraints on databases built from the old
    -- migrations and as partial indexes on ones built from schema/tables.sql.
    ALTER TABLE sys_dict_type DROP CONSTRAINT IF EXISTS uk_dict_type_code;
    ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS uk_dict_item_value;
    ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS uk_dict_item_default;
    ALTER TABLE sys_dict_type DROP CONSTRAINT IF EXISTS uk_dict_type_tenant_id;
    DROP INDEX IF EXISTS uk_dict_type_code;
    DROP INDEX IF EXISTS uk_dict_item_value;
    DROP INDEX IF EXISTS uk_dict_item_default;
    DROP INDEX IF EXISTS uk_dict_type_tenant_id;

    WITH keep AS (
      SELECT id,
        FIRST_VALUE(id) OVER (
          PARTITION BY code
          ORDER BY (deleted_at IS NULL) DESC, tenant_id DESC, id
        ) AS keep_id
      FROM sys_dict_type
    )
    UPDATE sys_dict_item di
       SET dict_type_id = k.keep_id
      FROM keep k
     WHERE di.dict_type_id = k.id
       AND di.dict_type_id <> k.keep_id;

    DELETE FROM sys_dict_item di
     USING sys_dict_item live
     WHERE live.dict_type_id = di.dict_type_id
       AND live.value = di.value
       AND live.deleted_at IS NULL
       AND di.deleted_at IS NOT NULL;

    DELETE FROM sys_dict_item di
     USING sys_dict_item older
     WHERE older.dict_type_id = di.dict_type_id
       AND older.value = di.value
       AND older.id < di.id;

    DELETE FROM sys_dict_type d
     USING (
       SELECT id,
         FIRST_VALUE(id) OVER (
           PARTITION BY code
           ORDER BY (deleted_at IS NULL) DESC, tenant_id DESC, id
         ) AS keep_id
       FROM sys_dict_type
     ) k
     WHERE d.id = k.id
       AND d.id <> k.keep_id;

    UPDATE sys_dict_item di
       SET is_default = FALSE
     WHERE di.is_default
       AND di.deleted_at IS NULL
       AND di.id <> (
         SELECT keep.id FROM sys_dict_item keep
          WHERE keep.dict_type_id = di.dict_type_id
            AND keep.is_default
            AND keep.deleted_at IS NULL
          ORDER BY keep.sort, keep.id
          LIMIT 1
       );

    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_dict_type;
    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_dict_item;
    DROP POLICY IF EXISTS tenant_isolation ON sys_dict_type;
    DROP POLICY IF EXISTS tenant_isolation ON sys_dict_item;
    ALTER TABLE sys_dict_type NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_dict_type DISABLE ROW LEVEL SECURITY;
    ALTER TABLE sys_dict_item NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_dict_item DISABLE ROW LEVEL SECURITY;

    ALTER TABLE sys_dict_type DROP COLUMN tenant_id;
    ALTER TABLE sys_dict_item DROP COLUMN tenant_id;

    CREATE UNIQUE INDEX uk_dict_type_code
      ON sys_dict_type (code) WHERE deleted_at IS NULL;
    CREATE UNIQUE INDEX uk_dict_item_value
      ON sys_dict_item (dict_type_id, value) WHERE deleted_at IS NULL;
    CREATE UNIQUE INDEX uk_dict_item_default
      ON sys_dict_item (dict_type_id) WHERE is_default = TRUE AND deleted_at IS NULL;
    ALTER TABLE sys_dict_item ADD CONSTRAINT fk_dict_item_type
      FOREIGN KEY (dict_type_id) REFERENCES sys_dict_type (id) ON DELETE CASCADE;
  END IF;
END $$`,

	// Migration 050: scheduled jobs become one global catalog. Same pattern as
	// dictionaries: merge duplicate codes, drop tenant_id / RLS, rebuild keys.
	`DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_scheduled_job'
      AND column_name = 'tenant_id'
  ) THEN
    ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS fk_job_log_job_tenant;
    ALTER TABLE sys_scheduled_job DROP CONSTRAINT IF EXISTS uk_scheduled_job_code;
    ALTER TABLE sys_scheduled_job DROP CONSTRAINT IF EXISTS uk_scheduled_job_tenant_id;
    DROP INDEX IF EXISTS uk_scheduled_job_code;
    DROP INDEX IF EXISTS uk_scheduled_job_tenant_id;
    DROP INDEX IF EXISTS idx_job_log_tenant_job;

    WITH keep AS (
      SELECT id,
        FIRST_VALUE(id) OVER (
          PARTITION BY code
          ORDER BY (deleted_at IS NULL) DESC, tenant_id DESC, id
        ) AS keep_id
      FROM sys_scheduled_job
    )
    UPDATE sys_scheduled_job_log jl
       SET job_id = k.keep_id,
           tenant_id = j.tenant_id
      FROM keep k
      JOIN sys_scheduled_job j ON j.id = k.keep_id
     WHERE jl.job_id = k.id
       AND jl.job_id <> k.keep_id;

    DELETE FROM sys_scheduled_job j
     USING (
       SELECT id,
         FIRST_VALUE(id) OVER (
           PARTITION BY code
           ORDER BY (deleted_at IS NULL) DESC, tenant_id DESC, id
         ) AS keep_id
       FROM sys_scheduled_job
     ) k
     WHERE j.id = k.id
       AND j.id <> k.keep_id;

    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_scheduled_job;
    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_scheduled_job_log;
    DROP POLICY IF EXISTS tenant_isolation ON sys_scheduled_job;
    DROP POLICY IF EXISTS tenant_isolation ON sys_scheduled_job_log;
    ALTER TABLE sys_scheduled_job NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_scheduled_job DISABLE ROW LEVEL SECURITY;
    ALTER TABLE sys_scheduled_job_log NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_scheduled_job_log DISABLE ROW LEVEL SECURITY;

    ALTER TABLE sys_scheduled_job DROP COLUMN tenant_id;
    ALTER TABLE sys_scheduled_job_log DROP COLUMN tenant_id;

    CREATE UNIQUE INDEX uk_scheduled_job_code
      ON sys_scheduled_job (code) WHERE deleted_at IS NULL;
    CREATE INDEX IF NOT EXISTS idx_job_log_job
      ON sys_scheduled_job_log (job_id, started_at);
    ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS fk_job_log_job;
    ALTER TABLE sys_scheduled_job_log ADD CONSTRAINT fk_job_log_job
      FOREIGN KEY (job_id) REFERENCES sys_scheduled_job (id) ON DELETE CASCADE;
  END IF;
END $$`,

	// Department, position and role codes are unique per tenant.
	// Username, menu, dictionary and job codes stay global. tenant_id has to
	// exist before the tenant-scoped indexes are rebuilt.
	`ALTER TABLE sys_department ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_position ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_role ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_department DROP CONSTRAINT IF EXISTS uk_department_code`,
	`DROP INDEX IF EXISTS uk_department_code`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_department_code ON sys_department (tenant_id, code) WHERE deleted_at IS NULL`,
	`ALTER TABLE sys_position DROP CONSTRAINT IF EXISTS uk_position_code`,
	`DROP INDEX IF EXISTS uk_position_code`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_position_code ON sys_position (tenant_id, code) WHERE deleted_at IS NULL`,
	`ALTER TABLE sys_user DROP CONSTRAINT IF EXISTS uk_user_username`,
	`DROP INDEX IF EXISTS uk_user_username`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_user_username ON sys_user (lower(username)) WHERE deleted_at IS NULL`,
	`DO $$ BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = 'public' AND table_name = 'sys_user' AND column_name = 'display_name'
  ) AND NOT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = 'public' AND table_name = 'sys_user' AND column_name = 'nickname'
  ) THEN
    ALTER TABLE sys_user RENAME COLUMN display_name TO nickname;
  END IF;
END $$`,
	`ALTER TABLE sys_user ADD COLUMN IF NOT EXISTS birthday DATE NULL`,
	`ALTER TABLE sys_user ADD COLUMN IF NOT EXISTS bio VARCHAR(500) NOT NULL DEFAULT ''`,
	`ALTER TABLE sys_role DROP CONSTRAINT IF EXISTS uk_role_code`,
	`DROP INDEX IF EXISTS uk_role_code`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_role_code ON sys_role (tenant_id, code) WHERE deleted_at IS NULL`,
	`ALTER TABLE sys_menu DROP CONSTRAINT IF EXISTS uk_menu_code`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_menu_code ON sys_menu (code) WHERE deleted_at IS NULL`,
	`ALTER TABLE sys_dict_type DROP CONSTRAINT IF EXISTS uk_dict_type_code`,
	`DROP INDEX IF EXISTS uk_dict_type_code`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_dict_type_code ON sys_dict_type (code) WHERE deleted_at IS NULL`,
	`ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS uk_dict_item_value`,
	`DROP INDEX IF EXISTS uk_dict_item_value`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_dict_item_value ON sys_dict_item (dict_type_id, value) WHERE deleted_at IS NULL`,
	// A dictionary type keeps at most one default item among LIVE rows. The
	// dedupe must run before the index: a database written by older builds may
	// hold several is_default=TRUE rows in one type, and the unique index would
	// refuse to build over them. The survivor is the first row in sort order
	// (id breaks ties), which is what the UI has always rendered as the
	// default. Idempotent: re-runs find nothing to clear.
	`UPDATE sys_dict_item SET is_default = FALSE, updated_at = NOW()
WHERE is_default = TRUE AND deleted_at IS NULL
  AND id <> (
    SELECT keep.id FROM sys_dict_item keep
    WHERE keep.dict_type_id = sys_dict_item.dict_type_id
      AND keep.is_default = TRUE AND keep.deleted_at IS NULL
    ORDER BY keep.sort, keep.id
    LIMIT 1
  )`,
	`ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS uk_dict_item_default`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_dict_item_default ON sys_dict_item (dict_type_id) WHERE is_default = TRUE AND deleted_at IS NULL`,
	// Global datetime display pattern used by the admin UI.
	`INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, remark)
SELECT
  'basic', 'system.dateTimeFormat', 'config.label.system_dateTimeFormat', 'string',
  'YYYY-MM-DD HH:mm:ss', 'YYYY-MM-DD HH:mm:ss', 'config.desc.system_dateTimeFormat'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config WHERE config_key = 'system.dateTimeFormat'
)`,
	// Site identity shown in the footer when the user enables it.
	`INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, remark)
SELECT v.grp, v.cfg_key, v.cfg_name, 'string', v.cfg_value, v.cfg_value, v.remark
FROM (VALUES
  ('basic', 'system.companyName', 'config.label.system_companyName', '', ''),
  ('basic', 'system.companySiteLink', 'config.label.system_companySiteLink', '', ''),
  ('basic', 'system.copyright', 'config.label.system_copyright', '', ''),
  ('basic', 'system.icp', 'config.label.system_icp', '', ''),
  ('basic', 'system.icpLink', 'config.label.system_icpLink', '', '')
) AS v(grp, cfg_key, cfg_name, cfg_value, remark)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config WHERE config_key = v.cfg_key
)`,
	// The self-explanatory footer fields lost their help text; clear the
	// stored message IDs so older databases do not leak them through the API.
	`UPDATE sys_config SET remark = ''
WHERE config_key IN ('system.companyName', 'system.companySiteLink', 'system.copyright', 'system.icp', 'system.icpLink')
  AND remark IN ('config.desc.system_companyName', 'config.desc.system_companySiteLink', 'config.desc.system_copyright', 'config.desc.system_icp', 'config.desc.system_icpLink')`,
	// Captcha style as a numeric enum: 0 = off, 1/2/3 = slide/click/rotate.
	// Bootstrap runs on every start, migrations only on an empty volume, so an
	// existing database needs this statement to get the config row at all.
	`INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, remark)
SELECT
  'security', 'security.captcha.type', 'config.label.security_captcha_type', 'number',
  '0', '0', 'config.desc.security_captcha_type'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config WHERE config_key = 'security.captcha.type'
)`,
	// Scheduled notice delivery: push when publish_at becomes due.
	// Historical already-visible rows are marked notified by the dispatcher
	// startup backfill so upgrading does not re-blast every published notice.
	`ALTER TABLE sys_notice ADD COLUMN IF NOT EXISTS notified_at TIMESTAMPTZ NULL`,
	`CREATE INDEX IF NOT EXISTS idx_notice_due_notify
  ON sys_notice (publish_at)
  WHERE deleted_at IS NULL AND status = 'published' AND notified_at IS NULL`,
	// Undo the short-lived scheduled_at split (mirrors
	// migrations/034_drop_notice_scheduled_at.sql). Idempotent when the column
	// was never added.
	`DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = 'public' AND table_name = 'sys_notice' AND column_name = 'scheduled_at'
  ) THEN
    UPDATE sys_notice
    SET status = 'published',
        publish_at = COALESCE(publish_at, scheduled_at, NOW())
    WHERE status = 'scheduled';
    UPDATE sys_notice
    SET publish_at = scheduled_at
    WHERE status = 'draft' AND publish_at IS NULL AND scheduled_at IS NOT NULL;
    DROP INDEX IF EXISTS idx_notice_due_publish;
    ALTER TABLE sys_notice DROP COLUMN scheduled_at;
  END IF;
END $$`,
	// Job identity is the row id. Move the translation anchor from job.<code>
	// to job.<id> before dropping the column; the view must stop selecting the
	// column first or Postgres refuses the DROP with a dependency error.
	`DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_scheduled_job'
      AND column_name = 'code'
  ) THEN
    DELETE FROM sys_translation target
     USING sys_translation source
      JOIN sys_scheduled_job j ON source.code = 'job.' || j.code
     WHERE target.code = 'job.' || j.id::text
       AND target.lang = source.lang;

    UPDATE sys_translation t
       SET code = 'job.' || j.id::text
      FROM sys_scheduled_job j
     WHERE t.code = 'job.' || j.code;

    DELETE FROM sys_translation_hidden_code target
     USING sys_translation_hidden_code source
      JOIN sys_scheduled_job j ON source.code = 'job.' || j.code
     WHERE target.code = 'job.' || j.id::text;

    UPDATE sys_translation_hidden_code h
       SET code = 'job.' || j.id::text
      FROM sys_scheduled_job j
     WHERE h.code = 'job.' || j.code;

    CREATE OR REPLACE VIEW v_preset_source_row AS
      SELECT 'menu'::text AS namespace, id, code AS code, name AS source,
             ''::text AS remark
      FROM sys_menu WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'role', id, code, name, remark FROM sys_role WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'dept', id, code, name, '' FROM sys_department WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'post', id, code, name, remark FROM sys_position WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'job', id, id::text, name, '' FROM sys_scheduled_job WHERE deleted_at IS NULL
      UNION ALL
      SELECT 'storage', id, storage_type, name, '' FROM sys_storage_config
        WHERE deleted_at IS NULL;

    ALTER TABLE sys_scheduled_job DROP CONSTRAINT IF EXISTS uk_scheduled_job_code;
    DROP INDEX IF EXISTS uk_scheduled_job_code;
    ALTER TABLE sys_scheduled_job DROP COLUMN code;
  END IF;
END $$`,
	`INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '推送到期通知公告', 'notice.notify_due',
  '* * * * *', '{}'::jsonb, 60, 1, TRUE, NOW() + INTERVAL '1 minute'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'notice.notify_due' AND deleted_at IS NULL
)`,
	// Auto-publish: drafts with a past-due publish_at become published, then
	// the due-notify job/dispatcher delivers them.
	`INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '自动发布到期公告', 'notice.publish_due',
  '* * * * *', '{}'::jsonb, 60, 1, TRUE, NOW() + INTERVAL '1 minute'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'notice.publish_due' AND deleted_at IS NULL
)`,
	// Outbox relay: publish pending sys_outbox rows once a minute.
	`INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '投递事务外盒', 'outbox.publish',
  '* * * * *', '{}'::jsonb, 60, 1, TRUE, NOW() + INTERVAL '1 minute'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'outbox.publish' AND deleted_at IS NULL
)`,
	// Hourly: trial/active past their end move to overdue, then overdue past
	// grace is cancelled and the tenant is suspended.
	`INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '对账订阅状态', 'billing.reconcile_subscriptions',
  '0 * * * *', '{}'::jsonb, 120, 1, TRUE, NOW() + INTERVAL '1 hour'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'billing.reconcile_subscriptions' AND deleted_at IS NULL
)`,
	// Daily: tenants whose purge_after has arrived are wiped. Tenant 1 is skipped.
	`INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '清理到期租户', 'tenant.purge_due',
  '0 3 * * *', '{}'::jsonb, 300, 1, TRUE, NOW() + INTERVAL '1 day'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'tenant.purge_due' AND deleted_at IS NULL
)`,
	// Daily: job attempt logs older than 30 days. sys_scheduled_job_log has one row per
	// attempt and no other retention path, so without this job it grows forever.
	`INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '清理任务执行日志', 'cleanup.job_logs',
  '40 3 * * *', '{"retentionDays": 30}'::jsonb, 120, 1, TRUE, NOW() + INTERVAL '1 day'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'cleanup.job_logs' AND deleted_at IS NULL
)`,
	// The translation page reads every preset text through these two views.
	// They live in migrations/001_system_init.sql, which the Postgres image only
	// runs against an empty data directory — a database initialised before the
	// views were added never gets them, and the page answers 500 with
	// `relation "v_preset_entity" does not exist`. Recreating them on every boot
	// is what makes the page work on an already-initialised database.
	//
	// Keep these definitions identical to schema/tables.sql: sqlc type-checks the
	// queries against that file, so a drift here only shows up at runtime.
	// Translation management offers menu permissions, built-in dictionary
	// items and operation labels (not dict types, roles, jobs, …). Runtime
	// lookups of other namespaces still read sys_translation by code.
	//
	// Older databases created this view with entity_key as its first column;
	// CREATE OR REPLACE VIEW cannot rename a column, so drop it first when the
	// shape is stale. Without this guard every restart dies with 42P16.
	`DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'v_preset_entity'
      AND ordinal_position = 1
      AND column_name <> 'code'
  ) OR EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'v_preset_entity'
      AND column_name = 'source'
      AND data_type <> 'character varying'
  ) THEN
    DROP VIEW IF EXISTS v_preset_entity;
  END IF;
END $$`,
	`CREATE OR REPLACE VIEW v_preset_entity AS
  SELECT 'menu.' || code AS code, name AS source, updated_at FROM sys_menu
    WHERE deleted_at IS NULL AND type IN ('page', 'directory')
  UNION ALL
  SELECT 'perm.' || code, name, updated_at FROM sys_menu
    WHERE deleted_at IS NULL AND type = 'button'
  UNION ALL
  SELECT 'dict.' || code, name, updated_at FROM sys_dict_type
    WHERE deleted_at IS NULL AND is_system = TRUE
  UNION ALL
  SELECT 'dict.' || dt.code || '.' || di.value, di.label, di.updated_at
    FROM sys_dict_item di JOIN sys_dict_type dt ON dt.id = di.dict_type_id
    WHERE di.deleted_at IS NULL AND dt.deleted_at IS NULL AND dt.is_system = TRUE
  UNION ALL
  SELECT code, value::varchar(128), updated_at FROM sys_translation
    WHERE lang = 'zh' AND code LIKE 'operation.%'`,
	// 047 added security_invoker only so the platform identity could read the
	// RLS-protected dictionary tables. Both joined tables are global now, and
	// CREATE OR REPLACE VIEW keeps the old reloption, so reset it explicitly.
	`ALTER VIEW v_preset_entity RESET (security_invoker)`,
	// Older databases created v_preset_source_row with source/remark as text
	// (earlier definitions cast one branch to text); the current definition
	// resolves source to varchar(128) from the name columns. CREATE OR REPLACE
	// VIEW cannot change a column type — 42P16 — so drop the stale shape first.
	`DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'v_preset_source_row'
      AND column_name = 'source'
      AND data_type <> 'character varying'
  ) THEN
    DROP VIEW IF EXISTS v_preset_source_row;
  END IF;
END $$`,
	`CREATE OR REPLACE VIEW v_preset_source_row AS
  SELECT 'menu'::text AS namespace, id, code AS code, name AS source,
         ''::text AS remark
  FROM sys_menu WHERE deleted_at IS NULL
  UNION ALL
  SELECT 'role', id, code, name, remark FROM sys_role WHERE deleted_at IS NULL
  UNION ALL
  SELECT 'dept', id, code, name, '' FROM sys_department WHERE deleted_at IS NULL
  UNION ALL
  SELECT 'post', id, code, name, remark FROM sys_position WHERE deleted_at IS NULL
  UNION ALL
  SELECT 'job', id, id::text, name, '' FROM sys_scheduled_job WHERE deleted_at IS NULL
  UNION ALL
  SELECT 'storage', id, storage_type, name, '' FROM sys_storage_config
    WHERE deleted_at IS NULL`,
	// Multi-tenant schema (migrations/013_multitenant.sql).
	// FORCE ROW LEVEL SECURITY applies to the table owner, so Bootstrap must
	// SET app.rls_bypass=on before these statements run.
	`CREATE OR REPLACE FUNCTION app_current_tenant_id()
RETURNS BIGINT LANGUAGE sql STABLE AS $$
  SELECT CASE
    WHEN current_setting('app.tenant_id', true) IS NULL THEN NULL
    WHEN btrim(current_setting('app.tenant_id', true)) = '' THEN NULL
    ELSE btrim(current_setting('app.tenant_id', true))::BIGINT
  END
$$`,
	`CREATE OR REPLACE FUNCTION app_rls_bypass()
RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
  SELECT lower(COALESCE(current_setting('app.rls_bypass', true), '')) IN ('on', 'true', '1')
$$`,
	`CREATE OR REPLACE FUNCTION app_fill_tenant_id()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  current_tenant BIGINT;
BEGIN
  IF NEW.tenant_id IS NULL OR NEW.tenant_id = 0 THEN
    current_tenant := app_current_tenant_id();
    IF current_tenant IS NULL OR current_tenant = 0 THEN
      RAISE EXCEPTION 'app.tenant_id is not set; refusing to guess a tenant for %', TG_TABLE_NAME
        USING ERRCODE = '23502';
    END IF;
    NEW.tenant_id := current_tenant;
  END IF;
  RETURN NEW;
END;
$$`,
	// trg_department_parent_tenant sorts before trg_fill_tenant_id, so the
	// parent check must resolve the tenant from the session instead of reading
	// NEW.tenant_id (which is still NULL at that point). Otherwise a child
	// department is rejected as "outside tenant <NULL>" on every insert.
	`CREATE OR REPLACE FUNCTION app_check_department_parent_tenant()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  current_tenant BIGINT;
BEGIN
  IF NEW.parent_id IS NULL OR NEW.parent_id = 0 THEN
    RETURN NEW;
  END IF;
  current_tenant := NEW.tenant_id;
  IF current_tenant IS NULL OR current_tenant = 0 THEN
    current_tenant := app_current_tenant_id();
  END IF;
  IF current_tenant IS NULL OR current_tenant = 0 THEN
    RETURN NEW;
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM sys_department parent
    WHERE parent.id = NEW.parent_id AND parent.tenant_id = current_tenant
  ) THEN
    RAISE EXCEPTION 'department % references parent % outside tenant %',
      NEW.id, NEW.parent_id, current_tenant
      USING ERRCODE = '23503';
  END IF;
  RETURN NEW;
END;
$$`,
	`CREATE TABLE IF NOT EXISTS sys_tenant (
  id BIGSERIAL,
  code VARCHAR(64) NOT NULL,
  name VARCHAR(128) NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  remark VARCHAR(500) NOT NULL DEFAULT '',
  slug VARCHAR(64) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  deleted_at TIMESTAMPTZ NULL,
  PRIMARY KEY (id)
)`,
	`ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS remark VARCHAR(500) NOT NULL DEFAULT ''`,
	`ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS purge_after TIMESTAMPTZ NULL`,
	`ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS purge_status VARCHAR(32) NOT NULL DEFAULT ''`,
	`ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS slug VARCHAR(64) NOT NULL DEFAULT ''`,
	`CREATE TABLE IF NOT EXISTS sys_tenant_member (
  tenant_id BIGINT NOT NULL,
  user_id BIGINT NOT NULL,
  department_id BIGINT NULL,
  is_tenant_admin BOOLEAN NOT NULL DEFAULT FALSE,
  is_platform_operator BOOLEAN NOT NULL DEFAULT FALSE,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  last_used_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (tenant_id, user_id)
)`,
	`ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS department_id BIGINT NULL`,
	`ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS is_tenant_admin BOOLEAN NOT NULL DEFAULT FALSE`,
	`ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS is_platform_operator BOOLEAN NOT NULL DEFAULT FALSE`,
	`ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS enabled BOOLEAN NOT NULL DEFAULT TRUE`,
	`ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS last_used_at TIMESTAMPTZ NULL`,
	`ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`,
	`ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`,
	`CREATE INDEX IF NOT EXISTS idx_tenant_member_user_last_used
  ON sys_tenant_member (user_id, last_used_at DESC NULLS LAST)`,
	`CREATE TABLE IF NOT EXISTS sys_plan (
  id BIGSERIAL,
  code VARCHAR(64) NOT NULL,
  name VARCHAR(128) NOT NULL,
  remark VARCHAR(500) NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  sort INT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (id)
)`,
	`CREATE TABLE IF NOT EXISTS sys_plan_entitlement (
  id BIGSERIAL,
  plan_id BIGINT NOT NULL,
  entitlement_key VARCHAR(128) NOT NULL,
  entitlement_value TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (id)
)`,
	`CREATE TABLE IF NOT EXISTS sys_tenant_subscription (
  id BIGSERIAL,
  tenant_id BIGINT NOT NULL,
  plan_id BIGINT NOT NULL,
  status VARCHAR(32) NOT NULL DEFAULT 'active',
  started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  ended_at TIMESTAMPTZ NULL,
  trial_ends_at TIMESTAMPTZ NULL,
  grace_ends_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (id)
)`,
	`ALTER TABLE sys_tenant_subscription ADD COLUMN IF NOT EXISTS trial_ends_at TIMESTAMPTZ NULL`,
	`ALTER TABLE sys_tenant_subscription ADD COLUMN IF NOT EXISTS grace_ends_at TIMESTAMPTZ NULL`,
	`CREATE TABLE IF NOT EXISTS sys_usage_counter (
  tenant_id BIGINT NOT NULL,
  quota_key VARCHAR(128) NOT NULL,
  period_key VARCHAR(32) NOT NULL,
  used_value BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (tenant_id, quota_key, period_key)
)`,
	`CREATE TABLE IF NOT EXISTS sys_tenant_quota (
  tenant_id BIGINT NOT NULL,
  quota_key VARCHAR(128) NOT NULL,
  limit_value BIGINT NOT NULL,
  used_value BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (tenant_id, quota_key)
)`,
	`CREATE TABLE IF NOT EXISTS sys_outbox (
  id BIGSERIAL,
  tenant_id BIGINT NOT NULL,
  event_type VARCHAR(128) NOT NULL,
  payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  attempts INT NOT NULL DEFAULT 0,
  last_error VARCHAR(1000) NOT NULL DEFAULT '',
  available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  sent_at TIMESTAMPTZ NULL,
  PRIMARY KEY (id)
)`,
	`ALTER TABLE sys_outbox ADD COLUMN IF NOT EXISTS attempts INT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_outbox ADD COLUMN IF NOT EXISTS last_error VARCHAR(1000) NOT NULL DEFAULT ''`,
	`ALTER TABLE sys_outbox ADD COLUMN IF NOT EXISTS available_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`,
	`ALTER TABLE sys_outbox ADD COLUMN IF NOT EXISTS sent_at TIMESTAMPTZ NULL`,
	`CREATE TABLE IF NOT EXISTS sys_tenant_impersonation (
  id BIGSERIAL,
  tenant_id BIGINT NOT NULL,
  actor_user_id BIGINT NOT NULL,
  target_user_id BIGINT NOT NULL,
  reason VARCHAR(500) NOT NULL DEFAULT '',
  started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  expires_at TIMESTAMPTZ NOT NULL,
  ended_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (id)
)`,
	// 013_multitenant.sql dropped this column, but 017_refresh_token_tenant.sql
	// restored it because a refresh session must remember its tenant. Keep the
	// repair idempotent: add-if-missing, never drop (dropping here undid 017 on
	// every boot and broke login with "column tenant_id does not exist").
	`ALTER TABLE sys_refresh_token ADD COLUMN IF NOT EXISTS tenant_id BIGINT NULL`,
	`ALTER TABLE sys_user_role ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_user_position ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_role_department ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_role_menu ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_file ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	// FILE-QUOTA-001: delete releases quota only for files whose bytes were
	// charged at upload time; see migrations/089_file_quota_consumed.sql.
	`ALTER TABLE sys_file ADD COLUMN IF NOT EXISTS quota_consumed BOOLEAN NOT NULL DEFAULT FALSE`,
	`ALTER TABLE sys_file_reference ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_notice ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_notice_read ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_notification ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`ALTER TABLE sys_operation_log ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL`,
	`DO $$
DECLARE
  target text;
BEGIN
  FOREACH target IN ARRAY ARRAY[
    'sys_department', 'sys_position', 'sys_role', 'sys_user_role', 'sys_user_position',
    'sys_role_department', 'sys_role_menu',
    'sys_file', 'sys_file_reference', 'sys_notice', 'sys_notice_read',
    'sys_notification',
    'sys_operation_log'
  ]
  LOOP
    EXECUTE format('UPDATE %I SET tenant_id = 1 WHERE tenant_id = 0', target);
  END LOOP;
END
$$`,
	// sys_config is platform-global (migrations/074). Drop the old mixed
	// tenant_id column/RLS if an upgraded database still carries them, then
	// keep a single unique key on config_key.
	`DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_config'
      AND column_name = 'tenant_id'
  ) THEN
    DELETE FROM sys_config WHERE tenant_id <> 0;
    DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_config;
    DROP TRIGGER IF EXISTS trg_fill_config_tenant_id ON sys_config;
    DROP POLICY IF EXISTS tenant_isolation ON sys_config;
    ALTER TABLE sys_config NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_config DISABLE ROW LEVEL SECURITY;
    ALTER TABLE sys_config DROP CONSTRAINT IF EXISTS uk_config_key;
    DROP INDEX IF EXISTS uk_config_key;
    ALTER TABLE sys_config DROP CONSTRAINT IF EXISTS uk_sys_config_key;
    DROP INDEX IF EXISTS uk_sys_config_key;
    ALTER TABLE sys_config DROP COLUMN tenant_id;
  END IF;
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'uk_sys_config_key'
      AND conrelid = 'sys_config'::regclass
  ) THEN
    ALTER TABLE sys_config DROP CONSTRAINT IF EXISTS uk_config_key;
    DROP INDEX IF EXISTS uk_config_key;
    ALTER TABLE sys_config ADD CONSTRAINT uk_sys_config_key UNIQUE (config_key);
  END IF;
END $$`,
	`DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_config`,
	`DROP TRIGGER IF EXISTS trg_fill_config_tenant_id ON sys_config`,
	`DROP FUNCTION IF EXISTS app_fill_config_tenant_id()`,
	// Tenant overrides of platform keys (migrations/074). Empty until a key
	// is allowlisted for tenant writes.
	`CREATE TABLE IF NOT EXISTS sys_tenant_config (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  config_group VARCHAR(64) NOT NULL,
  config_key VARCHAR(128) NOT NULL,
  config_value TEXT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  CONSTRAINT uk_tenant_config_key UNIQUE (tenant_id, config_key)
)`,
	`CREATE INDEX IF NOT EXISTS idx_tenant_config_tenant ON sys_tenant_config (tenant_id)`,
	`ALTER TABLE sys_config_log ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL DEFAULT 0`,
	// AUDIT-TENANT-011: the config-change log is tenant data. tenant_id 0 rows
	// (platform-scope changes) stay reachable only through the bypass identity.
	`CREATE INDEX IF NOT EXISTS idx_config_log_tenant_created
  ON sys_config_log (tenant_id, created_at DESC, id DESC)`,
	`ALTER TABLE sys_config_log ENABLE ROW LEVEL SECURITY`,
	`ALTER TABLE sys_config_log FORCE ROW LEVEL SECURITY`,
	`DROP POLICY IF EXISTS tenant_isolation ON sys_config_log`,
	`CREATE POLICY tenant_isolation ON sys_config_log
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())`,
	// Tenant-overridable gate (migrations/081 + 082). Basic site identity and
	// the notice revoke window are allowlisted; security policy stays platform-only.
	`ALTER TABLE sys_config ADD COLUMN IF NOT EXISTS tenant_overridable BOOLEAN NOT NULL DEFAULT FALSE`,
	`UPDATE sys_config SET tenant_overridable = FALSE
WHERE config_key IN (
  'security.inviteTtlHours',
  'system.scheduledPurgeDays',
  'mail.invite.baseUrl'
)
  AND tenant_overridable = TRUE`,
	`UPDATE sys_config SET tenant_overridable = TRUE
WHERE config_key IN (
  'system.dateTimeFormat',
  'system.companyName',
  'system.companySiteLink',
  'system.copyright',
  'system.icp',
  'system.icpLink',
  'notice.revokeWindowMinutes'
)
  AND tenant_overridable = FALSE`,
	`DELETE FROM sys_tenant_config
WHERE config_key IN (
  'security.inviteTtlHours',
  'system.scheduledPurgeDays',
  'mail.invite.baseUrl'
)`,
	`ALTER TABLE sys_tenant DROP CONSTRAINT IF EXISTS uk_tenant_code`,
	`DROP INDEX IF EXISTS uk_tenant_code`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_code ON sys_tenant (code) WHERE deleted_at IS NULL`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_plan_code ON sys_plan (code)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_plan_entitlement ON sys_plan_entitlement (plan_id, entitlement_key)`,
	// One open subscription per tenant. 013 only covered 'active', so a trial
	// or overdue row could coexist with another and the lifecycle read had to
	// pick one by ORDER BY id DESC.
	`DROP INDEX IF EXISTS uk_tenant_subscription_active`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_subscription_open ON sys_tenant_subscription (tenant_id) WHERE status IN ('trial', 'active', 'overdue')`,
	`CREATE INDEX IF NOT EXISTS idx_tenant_member_user ON sys_tenant_member (user_id)`,
	`CREATE INDEX IF NOT EXISTS idx_outbox_pending ON sys_outbox (status, id)`,
	`CREATE INDEX IF NOT EXISTS idx_tenant_impersonation_open ON sys_tenant_impersonation (tenant_id, actor_user_id) WHERE ended_at IS NULL`,
	`INSERT INTO sys_plan (id, code, name, remark, enabled, sort)
SELECT 1, 'free', '免费版', '平台内置免费套餐', TRUE, 0
WHERE NOT EXISTS (SELECT 1 FROM sys_plan WHERE id = 1 OR code = 'free')`,
	`INSERT INTO sys_plan_entitlement (plan_id, entitlement_key, entitlement_value)
SELECT p.id, 'quota.seats', '100'
FROM sys_plan p
WHERE p.code = 'free'
  AND NOT EXISTS (
    SELECT 1 FROM sys_plan_entitlement e
    WHERE e.plan_id = p.id AND e.entitlement_key = 'quota.seats'
  )`,
	`INSERT INTO sys_tenant (id, code, name, enabled, slug)
SELECT 1, 'default', '默认租户', TRUE, 'default'
WHERE NOT EXISTS (SELECT 1 FROM sys_tenant WHERE id = 1 OR code = 'default')`,
	// Same backfill as migrations/015_tenant_domains.sql. Runs after the
	// default tenant exists so a fresh database gets slug 'default' too.
	`DO $$
DECLARE
  rec record;
  candidate text;
BEGIN
  UPDATE sys_tenant
  SET slug = 'default', updated_at = NOW()
  WHERE id = 1 AND slug = '';

  FOR rec IN
    SELECT id, code FROM sys_tenant
    WHERE id <> 1 AND slug = '' AND deleted_at IS NULL
    ORDER BY id
  LOOP
    candidate := left(regexp_replace(lower(rec.code), '[^a-z0-9-]', '', 'g'), 63);
    IF candidate !~ '^[a-z][a-z0-9-]{1,62}$'
       OR EXISTS (
         SELECT 1 FROM sys_tenant
         WHERE deleted_at IS NULL AND slug = candidate AND id <> rec.id
       )
    THEN
      candidate := 't' || rec.id::text;
    END IF;
    IF EXISTS (
      SELECT 1 FROM sys_tenant
      WHERE deleted_at IS NULL AND slug = candidate AND id <> rec.id
    ) THEN
      candidate := 't' || rec.id::text || 'x';
    END IF;
    UPDATE sys_tenant
    SET slug = candidate, updated_at = NOW()
    WHERE id = rec.id AND slug = '';
  END LOOP;
END
$$`,
	`ALTER TABLE sys_tenant DROP CONSTRAINT IF EXISTS uk_tenant_slug`,
	`DROP INDEX IF EXISTS uk_tenant_slug`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_slug ON sys_tenant (slug) WHERE deleted_at IS NULL AND slug <> ''`,
	`CREATE TABLE IF NOT EXISTS sys_tenant_domain (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  host VARCHAR(255) NOT NULL,
  verified_at TIMESTAMPTZ NULL,
  is_primary BOOLEAN NOT NULL DEFAULT FALSE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_domain_host ON sys_tenant_domain (host)`,
	`CREATE INDEX IF NOT EXISTS idx_tenant_domain_tenant ON sys_tenant_domain (tenant_id)`,
	// Running rows are the only ones the stale-run reaper touches, and there
	// are only a handful of them at any moment, so this partial index stays
	// nearly empty while keeping the full-tick sweep off the main log index.
	`CREATE INDEX IF NOT EXISTS idx_job_log_unfinished ON sys_scheduled_job_log (started_at) WHERE finished_at IS NULL`,
	`INSERT INTO sys_tenant_subscription (tenant_id, plan_id, status)
SELECT t.id, p.id, 'active'
FROM sys_tenant t
CROSS JOIN sys_plan p
WHERE t.id = 1 AND p.code = 'free'
  AND NOT EXISTS (
    SELECT 1 FROM sys_tenant_subscription s
    WHERE s.tenant_id = t.id AND s.status IN ('trial', 'active', 'overdue')
  )`,
	// Soft-deleted accounts must not keep or regain memberships. Clean
	// legacy orphans first, then install the write guard (migrations/076),
	// then seed only live users into the default tenant.
	`DELETE FROM sys_tenant_member m
USING sys_user u
WHERE m.user_id = u.id AND u.deleted_at IS NOT NULL`,
	`CREATE OR REPLACE FUNCTION app_guard_deleted_user_membership()
RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
  is_deleted TIMESTAMPTZ;
BEGIN
  SELECT u.deleted_at INTO is_deleted
  FROM sys_user u
  WHERE u.id = NEW.user_id
  FOR SHARE;

  IF NOT FOUND THEN
    RAISE EXCEPTION 'user % does not exist', NEW.user_id USING ERRCODE = '23503';
  END IF;
  IF is_deleted IS NOT NULL THEN
    RAISE EXCEPTION 'user % is deleted', NEW.user_id USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$`,
	`DROP TRIGGER IF EXISTS trg_guard_deleted_user_membership ON sys_tenant_member`,
	`CREATE TRIGGER trg_guard_deleted_user_membership
  BEFORE INSERT OR UPDATE ON sys_tenant_member
  FOR EACH ROW EXECUTE FUNCTION app_guard_deleted_user_membership()`,
	`INSERT INTO sys_tenant_member (
  tenant_id, user_id, department_id, is_tenant_admin, is_platform_operator
)
SELECT 1, u.id, NULL::bigint, u.is_super_admin, u.is_super_admin
FROM sys_user u
WHERE u.deleted_at IS NULL
ON CONFLICT (tenant_id, user_id) DO NOTHING`,
	// Bootstrap memberships are inserted directly, so realign tenant 1's seat
	// counter with the rows that exist. Without this a later unbind would
	// decrement a counter that never counted these members.
	`UPDATE sys_tenant_quota q
SET used_value = (SELECT COUNT(*) FROM sys_tenant_member m WHERE m.tenant_id = 1),
    updated_at = NOW()
WHERE q.tenant_id = 1 AND q.quota_key = 'seats'`,
	// ---------------------------------------------------------------------
	// 019_tenant_lifecycle, repeated here because migrations only run against
	// an empty data directory: an existing deployment reaches its schema
	// through this list or not at all.
	// ---------------------------------------------------------------------
	// Platform staff are people, not a membership flag. No tenant_id and no
	// RLS: the directory is global, like sys_tenant_domain.
	`CREATE TABLE IF NOT EXISTS sys_platform_operator (
  user_id BIGINT PRIMARY KEY,
  granted_by BIGINT NOT NULL DEFAULT 0,
  note VARCHAR(255) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,
	`INSERT INTO sys_platform_operator (user_id, note)
SELECT m.user_id, 'migrated from sys_tenant_member.is_platform_operator'
FROM sys_tenant_member m
WHERE m.is_platform_operator
ON CONFLICT (user_id) DO NOTHING`,
	`INSERT INTO sys_platform_operator (user_id, note)
SELECT u.id, 'migrated from sys_user.is_super_admin'
FROM sys_user u
WHERE u.is_super_admin AND u.deleted_at IS NULL
ON CONFLICT (user_id) DO NOTHING`,
	`CREATE TABLE IF NOT EXISTS sys_tenant_invite (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  email VARCHAR(255) NOT NULL DEFAULT '',
  role_ids BIGINT[] NOT NULL DEFAULT '{}'::bigint[],
  department_id BIGINT NULL,
  is_tenant_admin BOOLEAN NOT NULL DEFAULT FALSE,
  token_hash CHAR(64) NOT NULL,
  status VARCHAR(16) NOT NULL DEFAULT 'pending',
  invited_by BIGINT NOT NULL,
  accepted_by BIGINT NULL,
  expires_at TIMESTAMPTZ NOT NULL,
  accepted_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_invite_token ON sys_tenant_invite (token_hash)`,
	`CREATE INDEX IF NOT EXISTS idx_tenant_invite_tenant ON sys_tenant_invite (tenant_id, id DESC)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_invite_pending_email
  ON sys_tenant_invite (tenant_id, lower(email))
  WHERE status = 'pending' AND email <> ''`,
	// Server-side invite email delivery (platform/mailer). Empty status means
	// "created before mail delivery existed" or "mail disabled at creation";
	// the frontend renders it as a dash rather than a failure.
	`ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS delivery_status VARCHAR(16) NOT NULL DEFAULT ''`,
	`ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS delivered_at TIMESTAMPTZ NULL`,
	`ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS delivery_error VARCHAR(500) NOT NULL DEFAULT ''`,
	// Optional target account for "pick an existing user" invites. Null means
	// the link is open (any signed-in account may accept, subject to email).
	`ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS invited_user_id BIGINT NULL`,
	`CREATE INDEX IF NOT EXISTS idx_tenant_invite_pending_user
  ON sys_tenant_invite (tenant_id, invited_user_id)
  WHERE status = 'pending' AND invited_user_id IS NOT NULL`,
	`ALTER TABLE sys_tenant_invite
  ADD COLUMN IF NOT EXISTS position_ids BIGINT[] NOT NULL DEFAULT '{}'::bigint[]`,
	// Heal tenants that have an administrator flag but no built-in tenant_admin
	// role. Tenants provisioned before the role existed (the bootstrap tenant 1
	// among them) could not be repaired from the UI: binding the flag to the
	// missing role failed and surfaced as "member not found". The statement below
	// then binds the freshly created role, and the boot menu sync grants it the
	// plan-bounded pages. Idempotent for fresh installs.
	`INSERT INTO sys_role (tenant_id, code, name, data_scope, sort, enabled, is_system, remark)
SELECT DISTINCT m.tenant_id, 'tenant_admin', '租户管理员', 0, 0, TRUE, TRUE, '租户内置管理员角色'
FROM sys_tenant_member m
WHERE m.is_tenant_admin = TRUE
  AND NOT EXISTS (
    SELECT 1
    FROM sys_role r
    WHERE r.tenant_id = m.tenant_id
      AND r.code = 'tenant_admin'
      AND r.deleted_at IS NULL
  )`,
	// Heal flag-only tenant admins: is_tenant_admin without the built-in
	// tenant_admin role left the sidebar empty. Idempotent for fresh installs.
	`INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
SELECT m.tenant_id, m.user_id, r.id, 0
FROM sys_tenant_member m
INNER JOIN sys_role r
  ON r.tenant_id = m.tenant_id
 AND r.code = 'tenant_admin'
 AND r.deleted_at IS NULL
WHERE m.is_tenant_admin = TRUE
  AND NOT EXISTS (
    SELECT 1
    FROM sys_user_role ur
    WHERE ur.user_id = m.user_id
      AND ur.role_id = r.id
  )`,
	// Outbound mail audit trail (migrations/073). Created here as well because
	// migrations only run against an empty volume: an existing database would
	// otherwise get the 邮件日志 menu with no table behind it.
	//
	// No app_fill_tenant_id trigger on purpose. tenant_id is always written
	// explicitly (0 = the settings-page test mail, which is platform-global),
	// and the trigger refuses 0 whenever the session has no tenant set — a
	// platform send would then fail instead of recording the row.
	`CREATE TABLE IF NOT EXISTS sys_mail_log (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL DEFAULT 0,
  source VARCHAR(32) NOT NULL DEFAULT '',
  recipient VARCHAR(255) NOT NULL DEFAULT '',
  subject VARCHAR(255) NOT NULL DEFAULT '',
  content TEXT NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'sent',
  error VARCHAR(1000) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,
	`ALTER TABLE sys_mail_log ADD COLUMN IF NOT EXISTS content TEXT NOT NULL DEFAULT ''`,
	`CREATE INDEX IF NOT EXISTS idx_mail_log_tenant_created
  ON sys_mail_log (tenant_id, created_at DESC, id DESC)`,
	`CREATE INDEX IF NOT EXISTS idx_mail_log_created
  ON sys_mail_log (created_at DESC, id DESC)`,
	`ALTER TABLE sys_mail_log ENABLE ROW LEVEL SECURITY`,
	`ALTER TABLE sys_mail_log FORCE ROW LEVEL SECURITY`,
	`DROP POLICY IF EXISTS tenant_isolation ON sys_mail_log`,
	`CREATE POLICY tenant_isolation ON sys_mail_log
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())`,
	// Page-view beacon for workbench PV/UV (migrations/077). Created here too
	// because migrations only run against an empty volume. tenant_id is always
	// written explicitly under the request transaction; no fill trigger.
	`CREATE TABLE IF NOT EXISTS sys_page_view (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL DEFAULT 0,
  user_id BIGINT NOT NULL,
  path VARCHAR(500) NOT NULL DEFAULT '',
  ip VARCHAR(64) NOT NULL DEFAULT '',
  user_agent VARCHAR(1000) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,
	`CREATE INDEX IF NOT EXISTS idx_page_view_tenant_created
  ON sys_page_view (tenant_id, created_at DESC, id DESC)`,
	`CREATE INDEX IF NOT EXISTS idx_page_view_tenant_created_user
  ON sys_page_view (tenant_id, created_at, user_id)`,
	`ALTER TABLE sys_page_view ENABLE ROW LEVEL SECURITY`,
	`ALTER TABLE sys_page_view FORCE ROW LEVEL SECURITY`,
	`DROP POLICY IF EXISTS tenant_isolation ON sys_page_view`,
	`CREATE POLICY tenant_isolation ON sys_page_view
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())`,
	// System-level mail service (SMTP engine in platform/mailer). tenant_id 0
	// keeps the rows platform-global; the password is SecretBox-encrypted by
	// the config update handler like every other is_secret value.
	`INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, is_secret, remark)
SELECT v.g, v.k, v.n, v.t, v.cv, v.dv, v.sec, v.rm
FROM (VALUES
  ('mail', 'mail.smtp.host',       'config.label.mail_smtp_host',       'string',  '',      '',      FALSE, 'config.desc.mail_smtp_host'),
  ('mail', 'mail.smtp.port',       'config.label.mail_smtp_port',       'number',  '465',   '465',   FALSE, 'config.desc.mail_smtp_port'),
  ('mail', 'mail.smtp.encryption', 'config.label.mail_smtp_encryption', 'string',  'tls',   'tls',   FALSE, 'config.desc.mail_smtp_encryption'),
  ('mail', 'mail.smtp.username',   'config.label.mail_smtp_username',   'string',  '',      '',      FALSE, 'config.desc.mail_smtp_username'),
  ('mail', 'mail.smtp.password',   'config.label.mail_smtp_password',   'string',  '',      '',      TRUE,  'config.desc.mail_smtp_password'),
  ('mail', 'mail.smtp.testTo',     'config.label.mail_smtp_testTo',     'string',  '',      '',      FALSE, 'config.desc.mail_smtp_testTo')
) AS v(g, k, n, t, cv, dv, sec, rm)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config c WHERE c.config_key = v.k
)`,
	// Invite links use the tenant domain / slug host; the old baseUrl key and
	// the retired SMTP on/off + sender fields have no consumer left.
	`DELETE FROM sys_config WHERE config_key IN (
  'mail.smtp.enabled', 'mail.smtp.from', 'mail.smtp.fromName', 'mail.invite.baseUrl'
)`,
	// Notice revoke window (migrations/012). Seeded here so bootstrap-only
	// repair paths still get the row and the tenant_overridable flag above.
	`INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, remark)
SELECT
  'notice', 'notice.revokeWindowMinutes', 'config.label.notice_revokeWindowMinutes', 'number',
  '5', '5', 'config.desc.notice_revokeWindowMinutes'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config WHERE config_key = 'notice.revokeWindowMinutes'
)`,
	`UPDATE sys_config SET tenant_overridable = TRUE
WHERE config_key = 'notice.revokeWindowMinutes' AND tenant_overridable = FALSE`,
	// The FK needs a unique key on the parent pair. Creating it here also
	// repairs a database that predates 016 on the upgrade path.
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_department_tenant_id ON sys_department (tenant_id, id)`,
	`DO $$
BEGIN
  ALTER TABLE sys_tenant_invite
    ADD CONSTRAINT fk_tenant_invite_department
    FOREIGN KEY (tenant_id, department_id) REFERENCES sys_department (tenant_id, id)
    DEFERRABLE INITIALLY DEFERRED;
EXCEPTION
  WHEN duplicate_object THEN NULL;
END
$$`,
	`ALTER TABLE sys_plan ADD COLUMN IF NOT EXISTS version INT NOT NULL DEFAULT 1`,
	`CREATE TABLE IF NOT EXISTS sys_plan_version (
  id BIGSERIAL PRIMARY KEY,
  plan_id BIGINT NOT NULL,
  version INT NOT NULL,
  snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_by BIGINT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_plan_version ON sys_plan_version (plan_id, version)`,
	`CREATE INDEX IF NOT EXISTS idx_plan_version_plan ON sys_plan_version (plan_id, version DESC)`,
	`ALTER TABLE sys_tenant_subscription ADD COLUMN IF NOT EXISTS plan_version_id BIGINT NULL`,
	`ALTER TABLE sys_tenant_subscription ADD COLUMN IF NOT EXISTS plan_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb`,
	// Pin existing plans and subscriptions to a snapshot so a later catalogue
	// edit cannot retroactively change what a subscriber bought.
	`INSERT INTO sys_plan_version (plan_id, version, snapshot)
SELECT p.id,
       p.version,
       jsonb_build_object(
         'planId', p.id,
         'code', p.code,
         'name', p.name,
         'version', p.version,
         'entitlements', COALESCE((
           SELECT jsonb_object_agg(e.entitlement_key, e.entitlement_value)
           FROM sys_plan_entitlement e
           WHERE e.plan_id = p.id
         ), '{}'::jsonb)
       )
FROM sys_plan p
WHERE NOT EXISTS (
  SELECT 1 FROM sys_plan_version v WHERE v.plan_id = p.id AND v.version = p.version
)`,
	`UPDATE sys_tenant_subscription s
SET plan_version_id = v.id,
    plan_snapshot = v.snapshot
FROM sys_plan_version v
WHERE v.plan_id = s.plan_id
  AND s.plan_snapshot = '{}'::jsonb
  AND v.version = (SELECT MAX(v2.version) FROM sys_plan_version v2 WHERE v2.plan_id = s.plan_id)`,
	`CREATE INDEX IF NOT EXISTS idx_usage_counter_tenant ON sys_usage_counter (tenant_id, quota_key, period_key)`,
	// Drop billing skeleton / unused override tables left from older boots.
	`DROP TABLE IF EXISTS sys_payment_event CASCADE`,
	`DROP TABLE IF EXISTS sys_invoice CASCADE`,
	`DROP TABLE IF EXISTS sys_tenant_entitlement CASCADE`,
	`UPDATE sys_menu SET deleted_at = NOW(), updated_at = NOW() WHERE code = 'platform_invoices' AND deleted_at IS NULL`,
	`DELETE FROM sys_translation WHERE code = 'menu.platform_invoices'`,

	// The seat quota is the one limit that predates usage metering, so its
	// used_value can disagree with the real member count. Align it once.
	`UPDATE sys_tenant_quota q
SET used_value = m.total, updated_at = NOW()
FROM (
  SELECT tenant_id, COUNT(*) AS total
  FROM sys_tenant_member
  WHERE enabled = TRUE
  GROUP BY tenant_id
) m
WHERE q.quota_key = 'seats'
  AND q.tenant_id = m.tenant_id
  AND q.used_value <> m.total`,
	`DO $$
DECLARE
  target text;
BEGIN
  FOREACH target IN ARRAY ARRAY[
    'sys_department', 'sys_position', 'sys_role', 'sys_user_role', 'sys_user_position',
    'sys_role_department', 'sys_role_menu',
    'sys_file', 'sys_file_reference', 'sys_notice', 'sys_notice_read',
    'sys_notification',
    'sys_operation_log',
    'sys_tenant_member', 'sys_tenant_subscription', 'sys_usage_counter',
    'sys_tenant_quota', 'sys_outbox', 'sys_tenant_impersonation',
    'sys_tenant_invite', 'sys_tenant_config'
  ]
  LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS trg_fill_tenant_id ON %I', target);
    EXECUTE format(
      'CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON %I FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id()',
      target
    );
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', target);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', target);
    EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %I', target);
    EXECUTE format(
      'CREATE POLICY tenant_isolation ON %I USING (app_rls_bypass() OR tenant_id = app_current_tenant_id()) WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())',
      target
    );
  END LOOP;
END
$$`,
	// sys_config is platform-global: no fill trigger and no RLS.
	`DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_config`,
	`DROP TRIGGER IF EXISTS trg_fill_config_tenant_id ON sys_config`,
	`DROP POLICY IF EXISTS tenant_isolation ON sys_config`,
	`ALTER TABLE sys_config NO FORCE ROW LEVEL SECURITY`,
	`ALTER TABLE sys_config DISABLE ROW LEVEL SECURITY`,
	`ALTER TABLE sys_tenant ENABLE ROW LEVEL SECURITY`,
	`ALTER TABLE sys_tenant FORCE ROW LEVEL SECURITY`,
	`DROP POLICY IF EXISTS tenant_isolation ON sys_tenant`,
	`CREATE POLICY tenant_isolation ON sys_tenant USING (app_rls_bypass() OR id = app_current_tenant_id()) WITH CHECK (app_rls_bypass() OR id = app_current_tenant_id())`,
	// Platform console. Super administrators see every visible menu
	// (ListAllVisibleMenus). These rows are not granted in sys_role_menu, so
	// other roles do not see them.
	`INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT 0, 'directory', '平台管理', 'platform', '/platform', '', '/platform/tenants', 'lucide:building-2', 70, TRUE, ''
WHERE NOT EXISTS (
  SELECT 1 FROM sys_menu WHERE code = 'platform' AND deleted_at IS NULL
)`,
	`INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '租户管理', 'platform_tenants', '/platform/tenants', '/platform/tenants/index', '', 'lucide:building', 71, TRUE, ''
FROM sys_menu p
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'platform_tenants' AND deleted_at IS NULL
  )`,
	`INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '套餐管理', 'platform_plans', '/platform/plans', '/platform/plans/index', '', 'lucide:package', 72, TRUE, ''
FROM sys_menu p
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'platform_plans' AND deleted_at IS NULL
  )`,
	`INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, visible, plugin_id)
SELECT p.id, 'page', '执行日志', 'system_job_log', '/platform/job-logs', '/system/job/log/index', '', 'lucide:scroll-text', 80, TRUE, FALSE, ''
FROM sys_menu p
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_job_log' AND deleted_at IS NULL
  )`,
	// Membership management lives under 系统管理 (2026-12-04). 组织权限 was
	// folded into 系统管理, so a member sits next to users, departments, roles
	// and notices. It must exist as a page before the permission sync runs,
	// because system:member:* buttons declare MenuCode=system_member: an
	// unresolvable parent would abort the boot for a core route.
	`INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '成员管理', 'system_member', '/settings/members', '/system/member/index', '', 'lucide:users-round', 21, TRUE, ''
FROM sys_menu p
WHERE p.code = 'settings' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_member' AND deleted_at IS NULL
  )`,
	// The single authority on where 成员管理 lives. Older installs may still
	// hang it under 组织权限 or 平台管理, so re-parent those rows here instead
	// of adding a second, opposed UPDATE further down this list.
	`UPDATE sys_menu
SET parent_id = (SELECT id FROM sys_menu WHERE code = 'settings' AND deleted_at IS NULL LIMIT 1),
    route_path = '/settings/members',
    sort = 21,
    updated_at = NOW()
WHERE code = 'system_member'
  AND deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM sys_menu WHERE code = 'settings' AND deleted_at IS NULL)
  AND (
    parent_id IS DISTINCT FROM (
      SELECT id FROM sys_menu WHERE code = 'settings' AND deleted_at IS NULL LIMIT 1
    )
    OR route_path IS DISTINCT FROM '/settings/members'
    OR sort IS DISTINCT FROM 21
  )`,
	`INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_member' AND deleted_at IS NULL
ON CONFLICT DO NOTHING`,
	// 邀请记录 is an audit page (2026-12-04): it lists every invitation and what
	// happened to it, so it belongs under 运维审计 rather than 成员管理. Issuing an
	// invitation stays on 成员管理, next to the member list it feeds. The page
	// reuses the system:member:* buttons, so no new permission code is added.
	// Sort 50 puts it first under 运维审计, above 在线用户 (sort 51).
	`INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '邀请记录', 'system_invite', '/operations/invites', '/system/invite/index', '', 'lucide:mail', 50, TRUE, ''
FROM sys_menu p
WHERE p.code = 'operations' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_invite' AND deleted_at IS NULL
  )`,
	`UPDATE sys_menu
SET parent_id = (SELECT id FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL LIMIT 1),
    route_path = '/operations/invites',
    component = '/system/invite/index',
    sort = 50,
    updated_at = NOW()
WHERE code = 'system_invite'
  AND deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL)
  AND (
    parent_id IS DISTINCT FROM (
      SELECT id FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL LIMIT 1
    )
    OR route_path IS DISTINCT FROM '/operations/invites'
    OR component IS DISTINCT FROM '/system/invite/index'
    OR sort IS DISTINCT FROM 50
  )`,
	`INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_invite' AND deleted_at IS NULL
ON CONFLICT DO NOTHING`,
	// 邮件日志 sits directly under 邀请记录 (50). The three existing operations
	// pages shift down by one so the order stays 邀请记录 → 邮件日志 → 在线用户.
	`INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '邮件日志', 'system_mail_log',
       '/operations/mail-logs', '/system/mail-log/index', '', 'lucide:mail-check', 51, TRUE, ''
FROM sys_menu p
WHERE p.code = 'operations' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_mail_log' AND deleted_at IS NULL
  )`,
	`UPDATE sys_menu
SET parent_id = (SELECT id FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL LIMIT 1),
    route_path = '/operations/mail-logs',
    component = '/system/mail-log/index',
    sort = 51,
    updated_at = NOW()
WHERE code = 'system_mail_log'
  AND deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL)
  AND (
    parent_id IS DISTINCT FROM (
      SELECT id FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL LIMIT 1
    )
    OR route_path IS DISTINCT FROM '/operations/mail-logs'
    OR component IS DISTINCT FROM '/system/mail-log/index'
    OR sort IS DISTINCT FROM 51
  )`,
	`INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_mail_log' AND deleted_at IS NULL
ON CONFLICT DO NOTHING`,
	// 租户设置 sits under 系统管理 after 成员管理 (27) (migrations/081).
	`INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '租户设置', 'system_tenant_config',
       '/settings/tenant-config', '/system/tenant-config/index', '', 'lucide:sliders-vertical', 28, TRUE, ''
FROM sys_menu p
WHERE p.code = 'settings' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_tenant_config' AND deleted_at IS NULL
  )`,
	`UPDATE sys_menu
SET parent_id = (SELECT id FROM sys_menu WHERE code = 'settings' AND deleted_at IS NULL LIMIT 1),
    route_path = '/settings/tenant-config',
    component = '/system/tenant-config/index',
    sort = 28,
    updated_at = NOW()
WHERE code = 'system_tenant_config'
  AND deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM sys_menu WHERE code = 'settings' AND deleted_at IS NULL)
  AND (
    parent_id IS DISTINCT FROM (
      SELECT id FROM sys_menu WHERE code = 'settings' AND deleted_at IS NULL LIMIT 1
    )
    OR route_path IS DISTINCT FROM '/settings/tenant-config'
    OR component IS DISTINCT FROM '/system/tenant-config/index'
    OR sort IS DISTINCT FROM 28
  )`,
	`INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_tenant_config' AND deleted_at IS NULL
ON CONFLICT DO NOTHING`,
	// The merged 系统管理 directory lands on its first page: 成员管理 (sort 21)
	// now sits ahead of 部门管理 (22).
	`UPDATE sys_menu
SET redirect = '/settings/members', updated_at = NOW()
WHERE code = 'settings'
  AND deleted_at IS NULL
  AND redirect IS DISTINCT FROM '/settings/members'`,
	`INSERT INTO sys_translation (code, lang, value)
SELECT v.code, 'en', v.value
FROM (VALUES
  ('menu.platform', 'Platform'),
  ('menu.platform_tenants', 'Tenants'),
  ('menu.platform_plans', 'Plans'),
  ('menu.system_member', 'Members'),
  ('menu.system_invite', 'Invite Records'),
  ('menu.system_mail_log', 'Mail Logs'),
  ('menu.system_tenant_config', 'Tenant Settings'),
  ('menu.system_job_log', 'Execution Logs')
) AS v(code, value)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_translation t
  WHERE t.code = v.code AND t.lang = 'en'
)`,

	// ---- schema hardening (migrations/022_schema_hardening.sql) ----------
	// 016's tenant-composite FKs lived only in its own file. Historical files are
	// baselined rather than replayed, so a database that never ran 016 would
	// keep missing them. Parent keys and FKs are (re)created here on every
	// start, which is also what keeps future rebuilds honest.
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_department_tenant_id ON sys_department (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_position_tenant_id ON sys_position (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_role_tenant_id ON sys_role (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_file_tenant_id ON sys_file (tenant_id, id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_notice_tenant_id ON sys_notice (tenant_id, id)`,
	// A child row that already points outside its tenant cannot satisfy the FK.
	// The reference is already invisible under RLS, so removing it loses
	// nothing; leaving it would block the constraint forever.
	`DELETE FROM sys_user_role ur
WHERE NOT EXISTS (SELECT 1 FROM sys_role r WHERE r.id = ur.role_id AND r.tenant_id = ur.tenant_id)`,
	`DELETE FROM sys_user_position up
WHERE NOT EXISTS (SELECT 1 FROM sys_position p WHERE p.id = up.position_id AND p.tenant_id = up.tenant_id)`,
	`DELETE FROM sys_role_department rd
WHERE NOT EXISTS (SELECT 1 FROM sys_department d WHERE d.id = rd.department_id AND d.tenant_id = rd.tenant_id)`,
	`DELETE FROM sys_file_reference fr
WHERE NOT EXISTS (SELECT 1 FROM sys_file f WHERE f.id = fr.file_id AND f.tenant_id = fr.tenant_id)`,
	`DELETE FROM sys_notice_read nr
WHERE NOT EXISTS (SELECT 1 FROM sys_notice n WHERE n.id = nr.notice_id AND n.tenant_id = nr.tenant_id)`,
	`DELETE FROM sys_scheduled_job_log jl
WHERE NOT EXISTS (SELECT 1 FROM sys_scheduled_job j WHERE j.id = jl.job_id)`,
	`DO $$
BEGIN
  ALTER TABLE sys_user_role ADD CONSTRAINT fk_user_role_role_tenant
    FOREIGN KEY (tenant_id, role_id) REFERENCES sys_role (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	`DO $$
BEGIN
  ALTER TABLE sys_user_position ADD CONSTRAINT fk_user_position_position_tenant
    FOREIGN KEY (tenant_id, position_id) REFERENCES sys_position (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	`DO $$
BEGIN
  ALTER TABLE sys_role_department ADD CONSTRAINT fk_role_department_department_tenant
    FOREIGN KEY (tenant_id, department_id) REFERENCES sys_department (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	`DO $$
BEGIN
  ALTER TABLE sys_dict_item ADD CONSTRAINT fk_dict_item_type
    FOREIGN KEY (dict_type_id) REFERENCES sys_dict_type (id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	`DO $$
BEGIN
  ALTER TABLE sys_file_reference ADD CONSTRAINT fk_file_reference_file_tenant
    FOREIGN KEY (tenant_id, file_id) REFERENCES sys_file (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	`DO $$
BEGIN
  ALTER TABLE sys_notice_read ADD CONSTRAINT fk_notice_read_notice_tenant
    FOREIGN KEY (tenant_id, notice_id) REFERENCES sys_notice (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	`DO $$
BEGIN
  ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS fk_job_log_job_tenant;
  ALTER TABLE sys_scheduled_job_log ADD CONSTRAINT fk_job_log_job
    FOREIGN KEY (job_id) REFERENCES sys_scheduled_job (id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	// Contact addresses are login/invite identities: a duplicate would make
	// `WHERE email = $1 LIMIT 1` bind an invite to an arbitrary account.
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_user_email ON sys_user (lower(email)) WHERE email <> '' AND deleted_at IS NULL`,
	`CREATE UNIQUE INDEX IF NOT EXISTS uk_user_mobile ON sys_user (mobile) WHERE mobile <> '' AND deleted_at IS NULL`,
	`DO $$
BEGIN
  ALTER TABLE sys_user ADD CONSTRAINT ck_sys_user_gender CHECK (gender IN (0,1,2));
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	`DO $$
BEGIN
  ALTER TABLE sys_outbox DROP CONSTRAINT IF EXISTS ck_sys_outbox_status;
  ALTER TABLE sys_outbox ADD CONSTRAINT ck_sys_outbox_status
    CHECK (status IN ('pending', 'sent', 'dead', 'processing'));
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	`DO $$
BEGIN
  ALTER TABLE sys_tenant_quota ADD CONSTRAINT ck_sys_tenant_quota_limit CHECK (limit_value >= 0);
EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
	// A single-column index on a nullable timestamp is never chosen for
	// `deleted_at IS NULL` (selectivity ~1) and only costs writes.
	`DROP INDEX IF EXISTS idx_department_deleted`,
	`DROP INDEX IF EXISTS idx_position_deleted`,
	`DROP INDEX IF EXISTS idx_user_deleted`,
	`DROP INDEX IF EXISTS idx_role_deleted`,
	`DROP INDEX IF EXISTS idx_menu_deleted`,
	`DROP INDEX IF EXISTS idx_dict_type_deleted`,
	`DROP INDEX IF EXISTS idx_dict_item_deleted`,
	`DROP INDEX IF EXISTS idx_auth_provider_deleted`,
	`DROP INDEX IF EXISTS idx_storage_deleted`,
	`DROP INDEX IF EXISTS idx_file_deleted`,
	`DROP INDEX IF EXISTS idx_notice_deleted`,
	`DROP INDEX IF EXISTS idx_scheduled_job_deleted`,
	// RLS appends `tenant_id = app_current_tenant_id()` to every statement, so
	// the hot paths need tenant_id first.
	`CREATE INDEX IF NOT EXISTS idx_notification_tenant_user ON sys_notification (tenant_id, user_id, created_at DESC)`,
	`CREATE INDEX IF NOT EXISTS idx_operation_log_tenant_created ON sys_operation_log (tenant_id, created_at DESC)`,
	`CREATE INDEX IF NOT EXISTS idx_login_log_tenant_created ON sys_login_log (tenant_id, created_at DESC, id DESC)`,
	`CREATE INDEX IF NOT EXISTS idx_notice_tenant_status ON sys_notice (tenant_id, status, publish_at)`,
	`CREATE INDEX IF NOT EXISTS idx_file_tenant_created ON sys_file (tenant_id, created_at DESC)`,
	`DROP INDEX IF EXISTS idx_job_log_tenant_job`,
	`CREATE INDEX IF NOT EXISTS idx_job_log_job ON sys_scheduled_job_log (job_id, started_at)`,
	`CREATE INDEX IF NOT EXISTS idx_file_reference_tenant_business ON sys_file_reference (tenant_id, business_type, business_id)`,
	`DROP INDEX IF EXISTS idx_notification_user_created`,
	`DROP INDEX IF EXISTS idx_file_reference_business`,
	// updated_at used to be maintained by hand in every statement. The trigger
	// only stamps when the statement did not set the column itself, so an
	// explicit SET updated_at (imports, backfills) still wins.
	`CREATE OR REPLACE FUNCTION app_touch_updated_at()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF NEW.updated_at IS NOT DISTINCT FROM OLD.updated_at THEN
    NEW.updated_at := NOW();
  END IF;
  RETURN NEW;
END;
$$`,
	`DO $$
DECLARE
  target text;
BEGIN
  FOR target IN
    SELECT c.relname
    FROM pg_class c
    JOIN pg_namespace n ON n.oid = c.relnamespace
    JOIN pg_attribute a ON a.attrelid = c.oid AND a.attname = 'updated_at' AND a.attnum > 0
    WHERE n.nspname = 'public' AND c.relkind = 'r'
  LOOP
    IF NOT EXISTS (
      SELECT 1 FROM pg_trigger t
      WHERE t.tgname = 'trg_touch_updated_at' AND t.tgrelid = target::regclass
    ) THEN
      EXECUTE format('CREATE TRIGGER trg_touch_updated_at BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION app_touch_updated_at()', target);
    END IF;
  END LOOP;
END $$`,
	`ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ NULL`,
	`ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`,

	// ---- global translations ---------------------------------------------
	// Translations are shared by the whole installation. Earlier builds stored
	// a tenant_id with platform defaults and per-tenant overrides; on an old
	// database this collapses those rows (the highest tenant used to win),
	// drops the column and removes the row-level policies. Fresh installs from
	// schema/tables.sql have no tenant_id and skip the whole block.
	`DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema()
      AND table_name = 'sys_translation'
      AND column_name = 'tenant_id'
  ) THEN
    DELETE FROM sys_translation t
    USING (
      SELECT entity_key, lang, MAX(tenant_id) AS keep_tenant
      FROM sys_translation
      GROUP BY entity_key, lang
      HAVING count(*) > 1
    ) d
    WHERE t.entity_key = d.entity_key
      AND t.lang = d.lang
      AND t.tenant_id < d.keep_tenant;

    ALTER TABLE sys_translation DROP CONSTRAINT IF EXISTS uk_translation_entity_lang;
    DROP INDEX IF EXISTS uk_translation_entity_lang;
    DROP INDEX IF EXISTS idx_translation_lang;
    DROP POLICY IF EXISTS tenant_isolation ON sys_translation;
    DROP POLICY IF EXISTS translation_read ON sys_translation;
    DROP POLICY IF EXISTS translation_write ON sys_translation;
    ALTER TABLE sys_translation NO FORCE ROW LEVEL SECURITY;
    ALTER TABLE sys_translation DISABLE ROW LEVEL SECURITY;
    ALTER TABLE sys_translation DROP COLUMN tenant_id;
    CREATE UNIQUE INDEX IF NOT EXISTS uk_translation_entity_lang
      ON sys_translation (entity_key, lang);
    CREATE INDEX IF NOT EXISTS idx_translation_lang ON sys_translation (lang);
  END IF;
END $$`,

	// Migration 045: a deleted code stays hidden from the translation page
	// until a translation is saved again. The preset entity itself is never
	// touched. Global table: no tenant_id and no RLS.
	`CREATE TABLE IF NOT EXISTS sys_translation_hidden_code (
  code VARCHAR(255) PRIMARY KEY,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`,

	// A tombstone only records "this translation was deleted": the delete
	// removes every row of the code in the same transaction, so a tombstone
	// that still has a translation is stale — the row came back through an
	// import, a seed or a direct write. Data wins, otherwise the page hides a
	// translation nobody can reach (a dictionary item whose Chinese is still
	// there but whose row vanished from the list).
	`DELETE FROM sys_translation_hidden_code h
  WHERE EXISTS (SELECT 1 FROM sys_translation t WHERE t.code = h.code)`,

	// ---- persistent machine-translation cache (migrations/041) ----
	`CREATE TABLE IF NOT EXISTS sys_translate_cache (
  cache_key VARCHAR(32) PRIMARY KEY,
  source_lang VARCHAR(16) NOT NULL,
  target_lang VARCHAR(16) NOT NULL,
  source_text TEXT NOT NULL,
  result_text TEXT NOT NULL,
  provider VARCHAR(32) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  expires_at TIMESTAMPTZ NOT NULL
)`,
	`CREATE INDEX IF NOT EXISTS idx_translate_cache_expires
  ON sys_translate_cache (expires_at)`,

	// ---- actor audit columns (migrations/023_actor_audit_columns.sql) ----
	// created_by/updated_by for tables a person maintains. 0 = no user
	// context (bootstrap, seed, plugin migration, scheduled job). No FK: 0 is
	// a sentinel, users are soft-deleted and platform operators act across
	// tenants. No trigger: system writes such as last_login_at, token_version
	// and quota counters must not overwrite the last human editor, so every
	// statement a person triggers sets updated_by itself.
	`ALTER TABLE sys_department ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_department ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_position ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_position ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_user ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_user ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_role ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_role ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_dict_type ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_dict_type ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_dict_item ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_dict_item ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_config ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_config ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_auth_provider ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_auth_provider ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_storage_config ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_storage_config ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	// migrations/087. Kept here because a baselined database does not replay it.
	`ALTER TABLE sys_storage_config ADD COLUMN IF NOT EXISTS path_style BOOLEAN NOT NULL DEFAULT FALSE`,
	`CREATE INDEX IF NOT EXISTS idx_user_avatar_file ON sys_user (avatar_file_id) WHERE avatar_file_id IS NOT NULL`,
	`ALTER TABLE sys_scheduled_job ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_scheduled_job ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_translation ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_translation ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	// Editor only: menu rows are mostly written by the route sync, and quota
	// counters by the request path, so there is no meaningful creator.
	`ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_tenant_quota ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	// sys_notice already had created_by. revoked_by keeps "who revoked it"
	// separate from "who edited it last".
	`ALTER TABLE sys_notice ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_notice ADD COLUMN IF NOT EXISTS revoked_by BIGINT NOT NULL DEFAULT 0`,
	`UPDATE sys_notice SET updated_by = created_by WHERE updated_by = 0 AND created_by > 0`,

	// ---- tenant, billing and membership audit columns
	// (migrations/024_tenant_billing_audit.sql) ----
	// The same convention as 023. Signup, provisioning, the free-plan seeds
	// and subscription transitions leave 0: no user is behind them.
	`ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_tenant_domain ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_tenant_domain ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_plan ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_plan ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_plan_entitlement ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0`,
	`ALTER TABLE sys_plan_entitlement ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0`,

	// ---- department note field (migrations/025_department_remark.sql) ----
	// Display-only: no logic branches on it, so an empty string is a valid value
	// for every existing department. The column used to be named description;
	// migrations/026_rename_description_to_remark.sql renames it on existing
	// databases and merges the value when both columns are present.
	`ALTER TABLE sys_department ADD COLUMN IF NOT EXISTS remark VARCHAR(500) NOT NULL DEFAULT ''`,

	// ---- audit column on every table (migrations/031_actor_audit_all_tables.sql) ----
	// 023/024 enumerated the business tables. The rule is now uniform: any table
	// with created_at gets created_by and any table with updated_at gets
	// updated_by, including logs, queues, relation tables and counters. Those
	// keep 0 (no user context), which the column contract already defines. The
	// loop also covers plugin tables and tables added later; it is a no-op once
	// both columns exist.
	`DO $$
DECLARE
  target text;
BEGIN
  FOR target IN
    SELECT c.relname
    FROM pg_class c
    JOIN pg_namespace n ON n.oid = c.relnamespace
    JOIN pg_attribute a ON a.attrelid = c.oid
      AND a.attname = 'created_at' AND a.attnum > 0 AND NOT a.attisdropped
    WHERE n.nspname = current_schema() AND c.relkind = 'r'
      AND NOT EXISTS (
        SELECT 1 FROM pg_attribute b
        WHERE b.attrelid = c.oid
          AND b.attname = 'created_by' AND b.attnum > 0 AND NOT b.attisdropped
      )
  LOOP
    EXECUTE format('ALTER TABLE %I ADD COLUMN created_by BIGINT NOT NULL DEFAULT 0', target);
  END LOOP;

  FOR target IN
    SELECT c.relname
    FROM pg_class c
    JOIN pg_namespace n ON n.oid = c.relnamespace
    JOIN pg_attribute a ON a.attrelid = c.oid
      AND a.attname = 'updated_at' AND a.attnum > 0 AND NOT a.attisdropped
    WHERE n.nspname = current_schema() AND c.relkind = 'r'
      AND NOT EXISTS (
        SELECT 1 FROM pg_attribute b
        WHERE b.attrelid = c.oid
          AND b.attname = 'updated_by' AND b.attnum > 0 AND NOT b.attisdropped
      )
  LOOP
    EXECUTE format('ALTER TABLE %I ADD COLUMN updated_by BIGINT NOT NULL DEFAULT 0', target);
  END LOOP;
END $$`,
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
	`DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu
  WHERE code IN ('ai_creation', 'ai_image', 'ai_video', 'ai_works', 'ai_ops')
)`,
	`DELETE FROM sys_menu
  WHERE code IN ('ai_creation', 'ai_image', 'ai_video', 'ai_works', 'ai_ops')`,
	// 接口管理 (removed 2026-10-29). Permission codes now live as button nodes
	// under the page they belong to, so the standalone page and its own
	// permission codes are gone.
	`DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu
  WHERE code = 'system_api_permission' OR code LIKE 'system:api-permission:%'
)`,
	`DELETE FROM sys_menu
  WHERE code = 'system_api_permission' OR code LIKE 'system:api-permission:%'`,
	// 我的账单 (removed 2026-11-27). Tenant-side billing page under 系统设置.
	// platform_invoices was retired earlier in this same block; subscription
	// and quota tables stay because plans/lifecycle still use them.
	`DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code = 'system_billing'
)`,
	`DELETE FROM sys_menu WHERE code = 'system_billing'`,
	`DELETE FROM sys_translation WHERE code = 'menu.system_billing'`,
	// 外部通知通道 (removed 2026-11-27). The plugin, its page and its generated
	// permission buttons are gone; the three notify_* tables are dropped above.
	`DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu
  WHERE code = 'notify_page' OR code LIKE 'notify:%'
)`,
	`DELETE FROM sys_menu WHERE code = 'notify_page' OR code LIKE 'notify:%'`,
	`DELETE FROM sys_plugin_migration WHERE plugin_id = 'notify'`,
	`DELETE FROM sys_plugin WHERE plugin_id = 'notify'`,
	// 缓存管理 (removed 2026-11-29). The page and its API endpoints are gone;
	// only the menu row, its role grants and its translation remain in old DBs.
	// Permission buttons (system:cache:manage) are soft-deleted by the startup
	// route sync, so no explicit button cleanup is needed here.
	`DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code = 'system_cache'
)`,
	`DELETE FROM sys_menu WHERE code = 'system_cache'`,
	`DELETE FROM sys_translation WHERE code = 'menu.system_cache'`,
	// 平台人员 (removed 2026-12-03). The platform console is gated by the super
	// administrator flag alone now, so the staff directory, the membership flag
	// and the page are gone. The drops live here, not only in the migration,
	// because migrations never run against an existing data directory.
	`DELETE FROM sys_role_menu WHERE menu_id IN (
	  SELECT id FROM sys_menu WHERE code = 'platform_operators'
	)`,
	`DELETE FROM sys_menu WHERE code = 'platform_operators'`,
	`DELETE FROM sys_translation WHERE code = 'menu.platform_operators'`,
	`DROP TABLE IF EXISTS sys_platform_operator`,
	`ALTER TABLE sys_tenant_member DROP COLUMN IF EXISTS is_platform_operator`,
	// 个人设置 (removed 2026-12-03). Profile, password and inbox are opened from
	// the header as fixed login-only routes — never from the sidebar — so the
	// directory, pages and any leftover permission buttons under them go.
	`WITH RECURSIVE personal AS (
	  SELECT id FROM sys_menu
	  WHERE code IN ('personal', 'profile', 'change_password', 'system_my_message')
	  UNION ALL
	  SELECT child.id FROM sys_menu child
	  INNER JOIN personal parent ON child.parent_id = parent.id
	)
	DELETE FROM sys_role_menu WHERE menu_id IN (SELECT id FROM personal)`,
	`WITH RECURSIVE personal AS (
	  SELECT id FROM sys_menu
	  WHERE code IN ('personal', 'profile', 'change_password', 'system_my_message')
	  UNION ALL
	  SELECT child.id FROM sys_menu child
	  INNER JOIN personal parent ON child.parent_id = parent.id
	)
	DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM personal)`,
	`WITH RECURSIVE personal AS (
	  SELECT id FROM sys_menu
	  WHERE code IN ('personal', 'profile', 'change_password', 'system_my_message')
	  UNION ALL
	  SELECT child.id FROM sys_menu child
	  INNER JOIN personal parent ON child.parent_id = parent.id
	)
	DELETE FROM sys_menu WHERE id IN (SELECT id FROM personal)`,
	`DELETE FROM sys_translation
  WHERE code IN ('menu.personal', 'menu.profile', 'menu.change_password', 'menu.system_my_message')`,
}

// seedStatements are idempotent DML. They run after bootstrap, under the same
// advisory lock as everything else.
var seedStatements = []string{
	// Menu IA restructure (2026-11-28): 系统设置→系统管理, new 运维审计, fold
	// 消息中心 / 文件中心 / 安全审计 / 运维工具 children into those two roots.
	// Runs before the retired-page deletes below so children move first.
	`UPDATE sys_menu
SET name = '系统管理', updated_at = NOW()
WHERE code = 'settings' AND deleted_at IS NULL AND name <> '系统管理'`,
	`UPDATE sys_menu
SET name = '配置管理', updated_at = NOW()
WHERE code = 'system_config' AND deleted_at IS NULL AND name <> '配置管理'`,
	`UPDATE sys_menu m
SET parent_id = p.id, name = '插件管理', route_path = '/platform/plugins',
    sort = 78, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_plugin' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id OR m.name <> '插件管理'
       OR m.route_path IS DISTINCT FROM '/platform/plugins' OR m.sort <> 78)`,
	// Ensure 运维审计 exists with the full "operations" code and routes
	// (fresh installs seed it as id 50 / code operations; upgrades rename the
	// former 安全审计 directory or the "ops" abbreviation in place).
	`UPDATE sys_menu
SET code = 'operations', name = '运维审计', route_path = '/operations',
    redirect = '/operations/online-users', icon = 'lucide:shield', sort = 50, updated_at = NOW()
WHERE code = 'security' AND deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL
  )`,
	`UPDATE sys_menu
SET code = 'operations', name = '运维审计', route_path = '/operations',
    redirect = '/operations/online-users', icon = 'lucide:shield', sort = 50, updated_at = NOW()
WHERE code = 'ops' AND deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL
  )`,
	`INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT 0, 'directory', '运维审计', 'operations', '/operations', '', '/operations/online-users', 'lucide:shield', 50, TRUE, ''
WHERE NOT EXISTS (
  SELECT 1 FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL
)`,
	`UPDATE sys_menu
SET name = '运维审计', route_path = '/operations',
    redirect = '/operations/online-users', icon = 'lucide:shield', sort = 50, updated_at = NOW()
WHERE code = 'operations' AND deleted_at IS NULL
  AND (name <> '运维审计' OR route_path <> '/operations'
       OR redirect <> '/operations/online-users' OR icon <> 'lucide:shield' OR sort <> 50)`,
	`UPDATE sys_translation SET code = 'menu.operations', updated_at = NOW()
WHERE code IN ('menu.security', 'menu.ops')
  AND NOT EXISTS (
    SELECT 1 FROM sys_translation t WHERE t.code = 'menu.operations' AND t.lang = sys_translation.lang
  )`,
	`UPDATE sys_translation SET value = 'Operations & Audit', updated_at = NOW()
WHERE code = 'menu.operations' AND lang = 'en' AND value <> 'Operations & Audit'`,
	`UPDATE sys_translation SET value = 'System Management', updated_at = NOW()
WHERE code = 'menu.settings' AND lang = 'en' AND value IN ('Settings', 'System Settings')`,
	`UPDATE sys_translation SET value = 'Configuration', updated_at = NOW()
WHERE code = 'menu.system_config' AND lang = 'en' AND value IN ('Config Parameters', 'Parameters')`,
	`UPDATE sys_translation SET value = 'Plugins', updated_at = NOW()
WHERE code = 'menu.system_plugin' AND lang = 'en' AND value IN ('Plugin Center', 'Plugins Center')`,
	`INSERT INTO sys_translation (code, lang, value)
SELECT 'menu.operations', 'en', 'Operations & Audit'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_translation t WHERE t.code = 'menu.operations' AND t.lang = 'en'
)`,
	// Re-parent and re-path pages under 系统管理 / 运维审计.
	// 文件管理 belongs to 系统管理 (2026-12-03): it is tenant content, not an
	// operator tool, so it sits next to 通知公告 and 参数配置.
	`UPDATE sys_menu m
SET parent_id = p.id, name = '文件管理', route_path = '/settings/files',
    sort = 26, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_file' AND m.deleted_at IS NULL
  AND p.code = 'settings' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.name <> '文件管理'
       OR m.route_path <> '/settings/files' OR m.sort <> 26)`,
	`UPDATE sys_translation SET value = 'File Management', updated_at = NOW()
WHERE code = 'menu.system_file' AND lang = 'en' AND value <> 'File Management'`,
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/settings/notices', sort = 25, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_notice' AND m.deleted_at IS NULL
  AND p.code = 'settings' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.route_path <> '/settings/notices' OR m.sort <> 25)`,
	// Platform console pages (2026-12-04). These are ordinary Permission
	// routes, so re-parenting alone would give tenants a half-empty 平台管理
	// folder; the plan/role grants are removed below and in migration 069.
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/translations',
    sort = 76, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_translation' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/translations' OR m.sort <> 76)`,
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/config',
    sort = 77, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_config' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/config' OR m.sort <> 77)`,
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/menus',
    sort = 74, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_menu' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/menus' OR m.sort <> 74)`,
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/dictionaries',
    sort = 75, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_dict' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/dictionaries' OR m.sort <> 75)`,
	// 组织权限 was folded into 系统管理; retire the empty directory and land
	// the merged directory on its first page.
	// 用户管理 is a platform-console page (2026-12-04, migration 071). Its
	// routes are ordinary Permission routes, so the plan/role grants are
	// removed below alongside the re-parent.
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/users',
    sort = 73, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_user' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/users' OR m.sort <> 73)`,
	`UPDATE sys_menu m
SET parent_id = p.id,
    route_path = v.route_path,
    sort = v.sort,
    updated_at = NOW()
FROM sys_menu p
CROSS JOIN (VALUES
  ('system_department', '/settings/departments', 22),
  ('system_position', '/settings/positions', 23),
  ('system_role', '/settings/roles', 24)
) AS v(code, route_path, sort)
WHERE p.code = 'settings' AND p.deleted_at IS NULL
  AND m.code = v.code AND m.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM v.route_path OR m.sort IS DISTINCT FROM v.sort)`,
	`UPDATE sys_menu
SET deleted_at = NOW(), updated_at = NOW()
WHERE code = 'organization' AND deleted_at IS NULL`,
	`DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM sys_menu WHERE code = 'organization')`,
	`DELETE FROM sys_plan_menu
WHERE menu_id IN (SELECT id FROM sys_menu WHERE code = 'organization')`,
	// PermissionCodes reads button rows, not pages: revoke the whole subtree
	// or tenant roles keep calling these APIs after the page disappears.
	`WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu
  WHERE code IN ('system_menu', 'system_dict', 'system_translation', 'system_config', 'system_plugin')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM moved)`,
	`WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu
  WHERE code IN ('system_menu', 'system_dict', 'system_translation', 'system_config', 'system_plugin')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM moved)
  AND role_id NOT IN (SELECT id FROM sys_role WHERE code = 'super_admin' AND deleted_at IS NULL)`,
	`WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code IN ('system_job', 'system_job_log')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM moved)`,
	`WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code IN ('system_job', 'system_job_log')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM moved)
  AND role_id NOT IN (SELECT id FROM sys_role WHERE code = 'super_admin' AND deleted_at IS NULL)`,
	`WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code = 'system_user'
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM moved)`,
	`WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code = 'system_user'
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM moved)
  AND role_id NOT IN (SELECT id FROM sys_role WHERE code = 'super_admin' AND deleted_at IS NULL)`,
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/operations/online-users', sort = 52, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_online' AND m.deleted_at IS NULL
  AND p.code = 'operations' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.route_path <> '/operations/online-users' OR m.sort <> 52)`,
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/operations/login-logs', sort = 53, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_login_log' AND m.deleted_at IS NULL
  AND p.code = 'operations' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.route_path <> '/operations/login-logs' OR m.sort <> 53)`,
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/operations/operation-logs', sort = 54, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_operation_log' AND m.deleted_at IS NULL
  AND p.code = 'operations' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.route_path <> '/operations/operation-logs' OR m.sort <> 54)`,
	// 定时任务 and its execution log are platform tools (2026-12-04). The
	// plan/role cleanup below keeps them out of the tenant sidebar.
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/jobs',
    sort = 79, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_job' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/jobs' OR m.sort <> 79)`,
	`UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/job-logs',
    sort = 80, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_job_log' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/job-logs' OR m.sort <> 80)`,
	`INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'operations' AND deleted_at IS NULL
ON CONFLICT DO NOTHING`,
	// Drop retired top-level directories and pages after children have moved.
	`DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code IN (
    'messages', 'files', 'file_assets', 'tools', 'security', 'ops',
    'my_messages', 'system_file_recycle', 'system_storage',
    'system_token', 'system_error_log', 'system_webhook'
  )
)`,
	`DELETE FROM sys_menu WHERE code IN (
  'messages', 'files', 'file_assets', 'tools', 'security', 'ops',
  'my_messages', 'system_file_recycle', 'system_storage',
  'system_token', 'system_error_log', 'system_webhook'
)`,
	`DELETE FROM sys_translation WHERE code IN (
  'menu.messages', 'menu.files', 'menu.file_assets', 'menu.tools', 'menu.security', 'menu.ops',
  'menu.my_messages', 'menu.system_file_recycle', 'menu.system_storage',
  'menu.system_token', 'menu.system_error_log', 'menu.system_webhook'
)`,
	// 成员管理 is re-parented once, in the membership seed above. 组织权限 was
	// retired in 069; do not reintroduce a competing UPDATE here — one menu,
	// one owner.

	// Seeded system dictionaries (migrations/001_system_init.sql seeds the same
	// rows with explicit ids on a fresh data directory; databases initialised
	// before the seed existed get them here instead). Explicit ids are avoided
	// in this path on purpose: a database that predates the seed may already
	// hold admin-created dictionary rows at those ids. The catalog is global,
	// so there is one type per code for every tenant.
	`INSERT INTO sys_dict_type (code, name, display_type, enabled, is_system, remark)
SELECT v.code, v.name, v.display_type, TRUE, TRUE, v.remark
FROM (VALUES
  ('user_sex', '性别', 'segmented', '通用性别选项'),
  ('priority', '优先级', 'segmented', '通用优先级选项'),
  ('mail_source', '邮件来源', 'dropdown', '系统邮件来源选项')
) AS v(code, name, display_type, remark)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_dict_type t
  WHERE t.code = v.code AND t.deleted_at IS NULL
)`,
	`INSERT INTO sys_dict_item (dict_type_id, label, value, color, css_class, sort, enabled, is_default, remark)
SELECT t.id, v.label, v.value, v.color, v.css_class, v.sort, TRUE, v.is_default, ''
FROM (VALUES
  ('user_sex', '男', 'male', 'blue', '', 1, TRUE),
  ('user_sex', '女', 'female', 'pink', '', 2, FALSE),
  ('user_sex', '保密', 'unknown', '', '', 3, FALSE),
  ('priority', '低', 'low', '', '', 1, FALSE),
  ('priority', '中', 'middle', 'blue', '', 2, TRUE),
  ('priority', '高', 'high', 'red', '', 3, FALSE),
  ('mail_source', '邀请邮件', 'invite', 'blue', '', 1, TRUE),
  ('mail_source', '测试邮件', 'test', 'default', '', 2, FALSE),
  ('mail_source', '验证码邮件', 'verify', 'green', '', 3, FALSE)
) AS v(type_code, label, value, color, css_class, sort, is_default)
JOIN sys_dict_type t ON t.code = v.type_code AND t.deleted_at IS NULL
WHERE NOT EXISTS (
  SELECT 1 FROM sys_dict_item i
  WHERE i.dict_type_id = t.id AND i.value = v.value AND i.deleted_at IS NULL
)`,
	// Databases seeded before 080 still carry the old "未知" label. Keep the
	// code (`unknown`) so the code→gender mapping stays stable, only fix the
	// presentation label. Operators who edited it deliberately are left alone.
	`UPDATE sys_dict_item i SET label = '保密', updated_at = NOW()
FROM sys_dict_type t
WHERE i.dict_type_id = t.id AND t.code = 'user_sex'
  AND i.value = 'unknown' AND i.label = '未知' AND i.deleted_at IS NULL`,
	`INSERT INTO sys_translation (code, lang, value)
SELECT v.code, 'en', v.value
FROM (VALUES
  ('dict.user_sex', 'Gender'),
  ('dict.priority', 'Priority'),
  ('dict.mail_source', 'Mail Source'),
  ('dict.user_sex.male', 'Male'),
  ('dict.user_sex.female', 'Female'),
  ('dict.user_sex.unknown', 'Undisclosed'),
  ('dict.priority.low', 'Low'),
  ('dict.priority.middle', 'Medium'),
  ('dict.priority.high', 'High'),
  ('dict.mail_source.invite', 'Invitation'),
  ('dict.mail_source.test', 'Test email'),
  ('dict.mail_source.verify', 'Verification code')
) AS v(code, value)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_translation t
  WHERE t.code = v.code AND t.lang = 'en'
)`,
	// Existing databases keep the old "Unknown" English value; bring it in line
	// with the Chinese label fix without touching operator customisations.
	`UPDATE sys_translation SET value = 'Undisclosed', updated_at = NOW()
WHERE code = 'dict.user_sex.unknown' AND lang = 'en' AND value = 'Unknown'`,
	// ---------------------------------------------------------------------
	// 055_plan_menus_subscription_constraints
	// ---------------------------------------------------------------------
	// A plan owns its menus, a seat limit and a storage limit. The menu set is
	// the tenant's upper bound, read on every request so a catalogue edit takes
	// effect for existing tenants without a manual upgrade.
	`CREATE TABLE IF NOT EXISTS sys_plan_menu (
  plan_id BIGINT NOT NULL,
  menu_id BIGINT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (plan_id, menu_id)
)`,
	`DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_plan_menu_plan') THEN
    ALTER TABLE sys_plan_menu
      ADD CONSTRAINT fk_plan_menu_plan
      FOREIGN KEY (plan_id) REFERENCES sys_plan (id) ON DELETE CASCADE;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_plan_menu_menu') THEN
    ALTER TABLE sys_plan_menu
      ADD CONSTRAINT fk_plan_menu_menu
      FOREIGN KEY (menu_id) REFERENCES sys_menu (id) ON DELETE CASCADE;
  END IF;
END
$$`,
	`CREATE INDEX IF NOT EXISTS idx_plan_menu_menu ON sys_plan_menu (menu_id)`,
	// The free plan keeps the pages the tenant_admin role had hard coded, so no
	// live tenant loses access when this table replaces that list.
	`INSERT INTO sys_plan_menu (plan_id, menu_id)
SELECT p.id, m.id
FROM sys_plan p
CROSS JOIN sys_menu m
WHERE p.code = 'free'
  AND m.deleted_at IS NULL
  AND m.code = ANY(ARRAY[
    'dashboard', 'system_member', 'system_invite', 'system_department', 'system_position',
    'system_role', 'system_notice', 'system_file',
    'system_online', 'system_mail_log', 'system_login_log', 'system_operation_log',
    'system_tenant_config'
  ])
ON CONFLICT (plan_id, menu_id) DO NOTHING`,
	`INSERT INTO sys_plan_entitlement (plan_id, entitlement_key, entitlement_value)
SELECT p.id, 'quota.storage_bytes', '10737418240'
FROM sys_plan p
WHERE p.code = 'free'
  AND NOT EXISTS (
    SELECT 1 FROM sys_plan_entitlement e
    WHERE e.plan_id = p.id AND e.entitlement_key = 'quota.storage_bytes'
  )`,
	// Quota rows were never written for tenants provisioned before this
	// existed, which silently disabled both limits.
	`INSERT INTO sys_tenant_quota (tenant_id, quota_key, limit_value, used_value)
SELECT s.tenant_id,
       substring(e.entitlement_key FROM 7),
       e.entitlement_value::bigint,
       0
FROM sys_tenant_subscription s
INNER JOIN sys_plan_entitlement e ON e.plan_id = s.plan_id
WHERE s.status IN ('trial', 'active', 'overdue')
  AND e.entitlement_key LIKE 'quota.%'
  AND e.entitlement_value ~ '^[0-9]+$'
  AND substring(e.entitlement_key FROM 7) <> ''
ON CONFLICT (tenant_id, quota_key) DO UPDATE
SET limit_value = EXCLUDED.limit_value, updated_at = NOW()`,
	`UPDATE sys_tenant_quota q
SET used_value = f.total, updated_at = NOW()
FROM (
  SELECT tenant_id, COALESCE(SUM(size), 0) AS total
  FROM sys_file
  WHERE deleted_at IS NULL AND status = 'ready'
  GROUP BY tenant_id
) f
WHERE q.quota_key = 'storage_bytes'
  AND q.tenant_id = f.tenant_id
  AND q.used_value = 0
  AND f.total > 0`,
	// Seats: the member count is the source of truth. Runs after the quota
	// rows above so a freshly materialised row starts aligned.
	`UPDATE sys_tenant_quota q
SET used_value = m.total, updated_at = NOW()
FROM (
  SELECT tenant_id, COUNT(*) AS total
  FROM sys_tenant_member
  WHERE enabled = TRUE
  GROUP BY tenant_id
) m
WHERE q.quota_key = 'seats'
  AND q.tenant_id = m.tenant_id
  AND q.used_value <> m.total`,
	`DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_subscription_tenant') THEN
    ALTER TABLE sys_tenant_subscription
      ADD CONSTRAINT fk_subscription_tenant
      FOREIGN KEY (tenant_id) REFERENCES sys_tenant (id);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_subscription_plan') THEN
    ALTER TABLE sys_tenant_subscription
      ADD CONSTRAINT fk_subscription_plan
      FOREIGN KEY (plan_id) REFERENCES sys_plan (id);
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_subscription_status') THEN
    ALTER TABLE sys_tenant_subscription
      ADD CONSTRAINT ck_subscription_status
      CHECK (status IN ('trial', 'active', 'overdue', 'cancelled'));
  END IF;
END
$$`,

	// ---------------------------------------------------------------------
	// 056_login_log_tenant
	// ---------------------------------------------------------------------
	// A login attempt belongs to a tenant. tenant_id 0 is "unattributed": the
	// username matched no account, so no tenant can own the row. Deliberately
	// no app_fill_tenant_id trigger — login runs before a tenant session
	// exists, and an explicit 0 must not be mistaken for "fill me in".
	`ALTER TABLE sys_login_log ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL DEFAULT 0`,
	`UPDATE sys_login_log l
SET tenant_id = m.tenant_id
FROM (
  SELECT user_id, MIN(tenant_id) AS tenant_id
  FROM sys_tenant_member
  WHERE enabled = TRUE
  GROUP BY user_id
  HAVING COUNT(*) = 1
) m
WHERE l.tenant_id = 0
  AND l.user_id IS NOT NULL
  AND l.user_id = m.user_id`,
	`UPDATE sys_login_log l
SET tenant_id = m.tenant_id
FROM sys_user u
JOIN (
  SELECT user_id, MIN(tenant_id) AS tenant_id
  FROM sys_tenant_member
  WHERE enabled = TRUE
  GROUP BY user_id
  HAVING COUNT(*) = 1
) m ON m.user_id = u.id
WHERE l.tenant_id = 0
  AND l.user_id IS NULL
  AND u.deleted_at IS NULL
  AND u.username = l.username`,
	`CREATE INDEX IF NOT EXISTS idx_login_log_tenant_created
  ON sys_login_log (tenant_id, created_at DESC, id DESC)`,
	`ALTER TABLE sys_login_log ENABLE ROW LEVEL SECURITY`,
	`ALTER TABLE sys_login_log FORCE ROW LEVEL SECURITY`,
	`DROP POLICY IF EXISTS tenant_isolation ON sys_login_log`,
	`CREATE POLICY tenant_isolation ON sys_login_log
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())`,

	// ---------------------------------------------------------------------
	// Menu scope retired (2026-12-03)
	// ---------------------------------------------------------------------
	// A plan may bind any live menu, so the scope column, its check, the
	// effective-scope helper and the plan-menu trigger are all gone. Every
	// statement is idempotent: after the first boot it matches nothing.
	`DROP TRIGGER IF EXISTS trg_plan_menu_scope ON sys_plan_menu`,
	`DROP FUNCTION IF EXISTS app_check_plan_menu_scope()`,
	`DROP FUNCTION IF EXISTS app_menu_effective_scope(bigint)`,
	`ALTER TABLE sys_menu DROP CONSTRAINT IF EXISTS ck_menu_scope`,
	`ALTER TABLE sys_menu DROP COLUMN IF EXISTS scope`,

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
	`DO $$
DECLARE
  target RECORD;
BEGIN
  FOR target IN
    SELECT c.relname AS tbl, a.attname AS col, s.relname AS seq
    FROM pg_class c
    JOIN pg_namespace n ON n.oid = c.relnamespace
    JOIN pg_depend d ON d.refobjid = c.oid AND d.deptype = 'a'
    JOIN pg_class s ON s.oid = d.objid AND s.relkind = 'S'
    JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = d.refobjsubid
    WHERE n.nspname = current_schema() AND c.relkind = 'r'
  LOOP
    EXECUTE format(
      'SELECT setval(%L, GREATEST((SELECT COALESCE(MAX(%I), 0) FROM %I), (SELECT last_value FROM %I)))',
      target.seq, target.col, target.tbl, target.seq
    );
  END LOOP;
END
$$`,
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
	if _, err := conn.ExecContext(ctx, `SELECT set_config('app.rls_bypass', 'on', false)`); err != nil {
		return err
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT set_config('app.rls_bypass', 'off', false)`)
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
		`SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`,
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
	rows, err := conn.QueryContext(ctx, `
SELECT conname FROM pg_constraint
WHERE connamespace = 'public'::regnamespace AND contype = 'f'`)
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
	`INSERT INTO sys_menu
  (parent_id, type, name, code, method, path, sort, enabled, plugin_id)
SELECT 0, 'button', p.name, p.code, p.method, p.path, 100, TRUE, ''
FROM sys_api_permission p
ON CONFLICT DO NOTHING`,
	`INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, rp.role_id, m.id
FROM sys_role_api_permission rp
INNER JOIN sys_api_permission p ON p.id = rp.permission_id
INNER JOIN sys_menu m ON m.code = p.code AND m.type = 'button'
ON CONFLICT DO NOTHING`,
	// Dependents first: the join table, then the grant table, then the catalog.
	`DROP TABLE IF EXISTS sys_menu_api_permission`,
	`DROP TABLE IF EXISTS sys_role_api_permission`,
	`DROP TABLE IF EXISTS sys_api_permission`,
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
		`SELECT to_regclass('public.sys_api_permission') IS NOT NULL`).Scan(&legacy); err != nil {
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
// tables before the catalog row that names them. Translation rows are keyed by
// 'menu.<code>' / 'perm.<code>' rather than by menu id, so they are cleaned
// while the plugin's sys_menu rows are still readable.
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
		if _, err := tx.ExecContext(ctx, `DROP TABLE IF EXISTS "`+table+`"`); err != nil {
			return fmt.Errorf("uninstall plugin %q: drop table %s: %w", pluginID, table, err)
		}
	}
	statements := []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM sys_plugin_migration WHERE plugin_id = $1`, []any{pluginID}},
		{`DELETE FROM sys_translation WHERE code IN (
		    SELECT 'menu.' || code FROM sys_menu WHERE plugin_id = $1
		    UNION ALL
		    SELECT 'perm.' || code FROM sys_menu WHERE plugin_id = $1
		  )`, []any{pluginID}},
		{`DELETE FROM sys_translation_hidden_code WHERE code IN (
		    SELECT 'menu.' || code FROM sys_menu WHERE plugin_id = $1
		    UNION ALL
		    SELECT 'perm.' || code FROM sys_menu WHERE plugin_id = $1
		  )`, []any{pluginID}},
		{`DELETE FROM sys_role_menu WHERE menu_id IN (SELECT id FROM sys_menu WHERE plugin_id = $1)`, []any{pluginID}},
		{`DELETE FROM sys_menu WHERE plugin_id = $1`, []any{pluginID}},
		{`DELETE FROM sys_plugin WHERE plugin_id = $1`, []any{pluginID}},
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
