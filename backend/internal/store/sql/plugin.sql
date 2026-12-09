-- name: NewPluginRepositoryExecSysJobLog
DO $$
BEGIN
  IF to_regclass('sys_job_log') IS NOT NULL
     AND to_regclass('sys_scheduled_job_log') IS NULL THEN
    ALTER TABLE sys_job_log RENAME TO sys_scheduled_job_log;
  END IF;
END $$

-- name: NewPluginRepositoryAlterSysTranslation
ALTER TABLE sys_translation DROP COLUMN IF EXISTS source_hash

-- name: NewPluginRepositoryExecColumns
DO $$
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
END $$

-- name: NewPluginRepositoryExecColumns2
DO $$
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
END $$

-- name: NewPluginRepositoryDropUkDictItemDefault
DROP INDEX IF EXISTS uk_dict_item_default

-- name: NewPluginRepositoryExecCurrentType
DO $$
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
END $$

-- name: NewPluginRepositoryDropIdxStorageDefault
DROP INDEX IF EXISTS idx_storage_default

-- name: NewPluginRepositoryDropIdxOutboxClaimed
DROP INDEX IF EXISTS idx_outbox_claimed

-- name: NewPluginRepositoryExecColumns3
DO $$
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
END $$

-- name: NewPluginRepositoryAlterSysScheduledJobLog
ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS ck_sys_scheduled_job_log_success

-- name: NewPluginRepositoryAlterSysScheduledJobLog2
ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS ck_sys_job_log_success

-- name: NewPluginRepositoryExecTables
DO $$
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
END $$

-- name: NewPluginRepositoryCreateIdxStorageDefault
CREATE INDEX IF NOT EXISTS idx_storage_default ON sys_storage_config (is_default, enabled)

-- name: NewPluginRepositoryExecCurrentType2
DO $$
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
END $$

-- name: NewPluginRepositoryExecColumns4
DO $$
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
END $$

-- name: NewPluginRepositoryCreateSysPlugin
CREATE TABLE IF NOT EXISTS sys_plugin (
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
)

-- name: NewPluginRepositoryAlterSysPlugin
ALTER TABLE sys_plugin ADD COLUMN IF NOT EXISTS installed_at TIMESTAMPTZ NULL

-- name: NewPluginRepositoryCreateSysPluginMigration
CREATE TABLE IF NOT EXISTS sys_plugin_migration (
  plugin_id VARCHAR(16) NOT NULL,
  version VARCHAR(32) NOT NULL,
  name VARCHAR(128) NOT NULL DEFAULT '',
  checksum VARCHAR(64) NOT NULL,
  applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (plugin_id, version)
)

-- name: NewPluginRepositoryAlterSysMenu
ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS plugin_id VARCHAR(16) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryCreateIdxMenuPluginId
CREATE INDEX IF NOT EXISTS idx_menu_plugin_id ON sys_menu (plugin_id)

-- name: NewPluginRepositoryAlterSysMenu2
ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS method VARCHAR(16) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryAlterSysMenu3
ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS path VARCHAR(255) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryAlterSysMenu4
ALTER TABLE sys_menu DROP COLUMN IF EXISTS is_sensitive

-- name: NewPluginRepositoryAlterSysMenu5
ALTER TABLE sys_menu DROP COLUMN IF EXISTS external_url

-- name: NewPluginRepositoryAlterSysMenu6
ALTER TABLE sys_menu DROP COLUMN IF EXISTS affix_tab

-- name: NewPluginRepositoryAlterSysMenu7
ALTER TABLE sys_menu DROP COLUMN IF EXISTS keep_alive

-- name: NewPluginRepositoryAlterSysMenu8
ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS visible BOOLEAN NOT NULL DEFAULT TRUE

-- name: NewPluginRepositoryAlterSysMenu9
ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS managed BOOLEAN NOT NULL DEFAULT FALSE

-- name: NewPluginRepositoryAlterSysMenu10
ALTER TABLE sys_menu DROP COLUMN IF EXISTS permission

-- name: NewPluginRepositoryDropSysUserNotifyPref
DROP TABLE IF EXISTS sys_user_notify_pref

-- name: NewPluginRepositoryDropNotifyLog
DROP TABLE IF EXISTS notify_log

-- name: NewPluginRepositoryDropNotifyTemplate
DROP TABLE IF EXISTS notify_template

-- name: NewPluginRepositoryDropNotifyChannel
DROP TABLE IF EXISTS notify_channel

-- name: NewPluginRepositoryDropSysWebhook
DROP TABLE IF EXISTS sys_webhook

-- name: NewPluginRepositoryDropSysApiToken
DROP TABLE IF EXISTS sys_api_token

-- name: NewPluginRepositoryDeleteSysConfig
DELETE FROM sys_config WHERE config_key = 'feature.apiToken.enabled'

-- name: NewPluginRepositoryDeleteSysPlanEntitlement
DELETE FROM sys_plan_entitlement WHERE entitlement_key = 'feature.apiToken.enabled'

-- name: NewPluginRepositoryDeleteSysConfig2
DELETE FROM sys_config WHERE config_key IN ('feature.notice.enabled', 'feature.fileUpload.enabled', 'feature.scheduler.enabled')

-- name: NewPluginRepositoryDeleteSysPlanEntitlement2
DELETE FROM sys_plan_entitlement WHERE entitlement_key IN ('feature.notice.enabled', 'feature.fileUpload.enabled', 'feature.scheduler.enabled')

-- name: NewPluginRepositoryDropSysErrorLog
DROP TABLE IF EXISTS sys_error_log

-- name: NewPluginRepositoryExecSysConfig
DO $$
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
	END $$

-- name: NewPluginRepositoryExecColumns5
DO $$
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
END $$

-- name: NewPluginRepositoryExecColumns6
DO $$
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
END $$

-- name: NewPluginRepositoryAlterSysDepartment
ALTER TABLE sys_department ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysPosition
ALTER TABLE sys_position ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysRole
ALTER TABLE sys_role ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysDepartment2
ALTER TABLE sys_department DROP CONSTRAINT IF EXISTS uk_department_code

-- name: NewPluginRepositoryDropUkDepartmentCode
DROP INDEX IF EXISTS uk_department_code

-- name: NewPluginRepositoryCreateUkDepartmentCode
CREATE UNIQUE INDEX IF NOT EXISTS uk_department_code ON sys_department (tenant_id, code) WHERE deleted_at IS NULL

-- name: NewPluginRepositoryAlterSysPosition2
ALTER TABLE sys_position DROP CONSTRAINT IF EXISTS uk_position_code

-- name: NewPluginRepositoryDropUkPositionCode
DROP INDEX IF EXISTS uk_position_code

-- name: NewPluginRepositoryCreateUkPositionCode
CREATE UNIQUE INDEX IF NOT EXISTS uk_position_code ON sys_position (tenant_id, code) WHERE deleted_at IS NULL

-- name: NewPluginRepositoryAlterSysUser
ALTER TABLE sys_user DROP CONSTRAINT IF EXISTS uk_user_username

-- name: NewPluginRepositoryDropUkUserUsername
DROP INDEX IF EXISTS uk_user_username

-- name: NewPluginRepositoryCreateUkUserUsername
CREATE UNIQUE INDEX IF NOT EXISTS uk_user_username ON sys_user (lower(username)) WHERE deleted_at IS NULL

-- name: NewPluginRepositoryExecColumns7
DO $$ BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = 'public' AND table_name = 'sys_user' AND column_name = 'display_name'
  ) AND NOT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = 'public' AND table_name = 'sys_user' AND column_name = 'nickname'
  ) THEN
    ALTER TABLE sys_user RENAME COLUMN display_name TO nickname;
  END IF;
END $$

-- name: NewPluginRepositoryAlterSysUser2
ALTER TABLE sys_user ADD COLUMN IF NOT EXISTS birthday DATE NULL

-- name: NewPluginRepositoryAlterSysUser3
ALTER TABLE sys_user ADD COLUMN IF NOT EXISTS bio VARCHAR(500) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryAlterSysRole2
ALTER TABLE sys_role DROP CONSTRAINT IF EXISTS uk_role_code

-- name: NewPluginRepositoryDropUkRoleCode
DROP INDEX IF EXISTS uk_role_code

-- name: NewPluginRepositoryCreateUkRoleCode
CREATE UNIQUE INDEX IF NOT EXISTS uk_role_code ON sys_role (tenant_id, code) WHERE deleted_at IS NULL

-- name: NewPluginRepositoryAlterSysMenu11
ALTER TABLE sys_menu DROP CONSTRAINT IF EXISTS uk_menu_code

-- name: NewPluginRepositoryCreateUkMenuCode
CREATE UNIQUE INDEX IF NOT EXISTS uk_menu_code ON sys_menu (code) WHERE deleted_at IS NULL

-- name: NewPluginRepositoryAlterSysDictType
ALTER TABLE sys_dict_type DROP CONSTRAINT IF EXISTS uk_dict_type_code

-- name: NewPluginRepositoryDropUkDictTypeCode
DROP INDEX IF EXISTS uk_dict_type_code

-- name: NewPluginRepositoryCreateUkDictTypeCode
CREATE UNIQUE INDEX IF NOT EXISTS uk_dict_type_code ON sys_dict_type (code) WHERE deleted_at IS NULL

-- name: NewPluginRepositoryAlterSysDictItem
ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS uk_dict_item_value

-- name: NewPluginRepositoryDropUkDictItemValue
DROP INDEX IF EXISTS uk_dict_item_value

-- name: NewPluginRepositoryCreateUkDictItemValue
CREATE UNIQUE INDEX IF NOT EXISTS uk_dict_item_value ON sys_dict_item (dict_type_id, value) WHERE deleted_at IS NULL

-- name: NewPluginRepositoryUpdateSysDictItem
UPDATE sys_dict_item SET is_default = FALSE, updated_at = NOW()
WHERE is_default = TRUE AND deleted_at IS NULL
  AND id <> (
    SELECT keep.id FROM sys_dict_item keep
    WHERE keep.dict_type_id = sys_dict_item.dict_type_id
      AND keep.is_default = TRUE AND keep.deleted_at IS NULL
    ORDER BY keep.sort, keep.id
    LIMIT 1
  )

-- name: NewPluginRepositoryAlterSysDictItem2
ALTER TABLE sys_dict_item DROP CONSTRAINT IF EXISTS uk_dict_item_default

-- name: NewPluginRepositoryCreateUkDictItemDefault
CREATE UNIQUE INDEX IF NOT EXISTS uk_dict_item_default ON sys_dict_item (dict_type_id) WHERE is_default = TRUE AND deleted_at IS NULL

-- name: NewPluginRepositoryInsertSysConfig
INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, remark)
SELECT
  'basic', 'system.dateTimeFormat', 'config.label.system_dateTimeFormat', 'string',
  'YYYY-MM-DD HH:mm:ss', 'YYYY-MM-DD HH:mm:ss', 'config.desc.system_dateTimeFormat'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config WHERE config_key = 'system.dateTimeFormat'
)

-- name: NewPluginRepositoryInsertSysConfig2
INSERT INTO sys_config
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
)

-- name: NewPluginRepositoryUpdateSysConfig
UPDATE sys_config SET remark = ''
WHERE config_key IN ('system.companyName', 'system.companySiteLink', 'system.copyright', 'system.icp', 'system.icpLink')
  AND remark IN ('config.desc.system_companyName', 'config.desc.system_companySiteLink', 'config.desc.system_copyright', 'config.desc.system_icp', 'config.desc.system_icpLink')

-- name: NewPluginRepositoryInsertSysConfig3
INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, remark)
SELECT
  'security', 'security.captcha.type', 'config.label.security_captcha_type', 'number',
  '0', '0', 'config.desc.security_captcha_type'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config WHERE config_key = 'security.captcha.type'
)

-- name: NewPluginRepositoryAlterSysNotice
ALTER TABLE sys_notice ADD COLUMN IF NOT EXISTS notified_at TIMESTAMPTZ NULL

-- name: NewPluginRepositoryCreateIdxNoticeDueNotify
CREATE INDEX IF NOT EXISTS idx_notice_due_notify
  ON sys_notice (publish_at)
  WHERE deleted_at IS NULL AND status = 'published' AND notified_at IS NULL

-- name: NewPluginRepositoryExecColumns8
DO $$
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
END $$

-- name: NewPluginRepositoryExecColumns9
DO $$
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
END $$

-- name: NewPluginRepositoryInsertSysScheduledJob
INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '推送到期通知公告', 'notice.notify_due',
  '* * * * *', '{}'::jsonb, 60, 1, TRUE, NOW() + INTERVAL '1 minute'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'notice.notify_due' AND deleted_at IS NULL
)

-- name: NewPluginRepositoryInsertSysScheduledJob2
INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '自动发布到期公告', 'notice.publish_due',
  '* * * * *', '{}'::jsonb, 60, 1, TRUE, NOW() + INTERVAL '1 minute'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'notice.publish_due' AND deleted_at IS NULL
)

-- name: NewPluginRepositoryInsertSysScheduledJob3
INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '投递事务外盒', 'outbox.publish',
  '* * * * *', '{}'::jsonb, 60, 1, TRUE, NOW() + INTERVAL '1 minute'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'outbox.publish' AND deleted_at IS NULL
)

-- name: NewPluginRepositoryInsertSysScheduledJob4
INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '对账订阅状态', 'billing.reconcile_subscriptions',
  '0 * * * *', '{}'::jsonb, 120, 1, TRUE, NOW() + INTERVAL '1 hour'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'billing.reconcile_subscriptions' AND deleted_at IS NULL
)

-- name: NewPluginRepositoryInsertSysScheduledJob5
INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '清理到期租户', 'tenant.purge_due',
  '0 3 * * *', '{}'::jsonb, 300, 1, TRUE, NOW() + INTERVAL '1 day'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'tenant.purge_due' AND deleted_at IS NULL
)

-- name: NewPluginRepositoryInsertSysScheduledJob6
INSERT INTO sys_scheduled_job
  (name, handler, cron_expression, payload, timeout_seconds, max_retries, enabled, next_run_at)
SELECT
  '清理任务执行日志', 'cleanup.job_logs',
  '40 3 * * *', '{"retentionDays": 30}'::jsonb, 120, 1, TRUE, NOW() + INTERVAL '1 day'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_scheduled_job
  WHERE handler = 'cleanup.job_logs' AND deleted_at IS NULL
)

-- name: NewPluginRepositoryExecColumns10
DO $$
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
END $$

-- name: NewPluginRepositoryCreateVPresetEntity
CREATE OR REPLACE VIEW v_preset_entity AS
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
    WHERE lang = 'zh' AND code LIKE 'operation.%'

-- name: NewPluginRepositoryAlterVPresetEntity
ALTER VIEW v_preset_entity RESET (security_invoker)

-- name: NewPluginRepositoryExecColumns11
DO $$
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
END $$

-- name: NewPluginRepositoryCreateVPresetSourceRow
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
    WHERE deleted_at IS NULL

-- name: NewPluginRepositoryCreateAppCurrentTenantId
CREATE OR REPLACE FUNCTION app_current_tenant_id()
RETURNS BIGINT LANGUAGE sql STABLE AS $$
  SELECT CASE
    WHEN current_setting('app.tenant_id', true) IS NULL THEN NULL
    WHEN btrim(current_setting('app.tenant_id', true)) = '' THEN NULL
    ELSE btrim(current_setting('app.tenant_id', true))::BIGINT
  END
$$

-- name: NewPluginRepositoryCreateAppRlsBypass
CREATE OR REPLACE FUNCTION app_rls_bypass()
RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
  SELECT lower(COALESCE(current_setting('app.rls_bypass', true), '')) IN ('on', 'true', '1')
$$

-- name: NewPluginRepositoryCreateAppFillTenantId
CREATE OR REPLACE FUNCTION app_fill_tenant_id()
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
$$

-- name: NewPluginRepositoryCreateAppCheckDepartmentParentTenant
CREATE OR REPLACE FUNCTION app_check_department_parent_tenant()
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
$$

-- name: NewPluginRepositoryCreateSysTenant
CREATE TABLE IF NOT EXISTS sys_tenant (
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
)

-- name: NewPluginRepositoryAlterSysTenant
ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS remark VARCHAR(500) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryAlterSysTenant2
ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS purge_after TIMESTAMPTZ NULL

-- name: NewPluginRepositoryAlterSysTenant3
ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS purge_status VARCHAR(32) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryAlterSysTenant4
ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS slug VARCHAR(64) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryCreateSysTenantMember
CREATE TABLE IF NOT EXISTS sys_tenant_member (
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
)

-- name: NewPluginRepositoryAlterSysTenantMember
ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS department_id BIGINT NULL

-- name: NewPluginRepositoryAlterSysTenantMember2
ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS is_tenant_admin BOOLEAN NOT NULL DEFAULT FALSE

-- name: NewPluginRepositoryAlterSysTenantMember3
ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS is_platform_operator BOOLEAN NOT NULL DEFAULT FALSE

-- name: NewPluginRepositoryAlterSysTenantMember4
ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS enabled BOOLEAN NOT NULL DEFAULT TRUE

-- name: NewPluginRepositoryAlterSysTenantMember5
ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS last_used_at TIMESTAMPTZ NULL

-- name: NewPluginRepositoryAlterSysTenantMember6
ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()

-- name: NewPluginRepositoryAlterSysTenantMember7
ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()

-- name: NewPluginRepositoryCreateIdxTenantMemberUserLastUsed
CREATE INDEX IF NOT EXISTS idx_tenant_member_user_last_used
  ON sys_tenant_member (user_id, last_used_at DESC NULLS LAST)

-- name: NewPluginRepositoryCreateSysPlan
CREATE TABLE IF NOT EXISTS sys_plan (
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
)

-- name: NewPluginRepositoryCreateSysPlanEntitlement
CREATE TABLE IF NOT EXISTS sys_plan_entitlement (
  id BIGSERIAL,
  plan_id BIGINT NOT NULL,
  entitlement_key VARCHAR(128) NOT NULL,
  entitlement_value TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (id)
)

-- name: NewPluginRepositoryCreateSysTenantSubscription
CREATE TABLE IF NOT EXISTS sys_tenant_subscription (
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
)

-- name: NewPluginRepositoryAlterSysTenantSubscription
ALTER TABLE sys_tenant_subscription ADD COLUMN IF NOT EXISTS trial_ends_at TIMESTAMPTZ NULL

-- name: NewPluginRepositoryAlterSysTenantSubscription2
ALTER TABLE sys_tenant_subscription ADD COLUMN IF NOT EXISTS grace_ends_at TIMESTAMPTZ NULL

-- name: NewPluginRepositoryCreateSysUsageCounter
CREATE TABLE IF NOT EXISTS sys_usage_counter (
  tenant_id BIGINT NOT NULL,
  quota_key VARCHAR(128) NOT NULL,
  period_key VARCHAR(32) NOT NULL,
  used_value BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (tenant_id, quota_key, period_key)
)

-- name: NewPluginRepositoryCreateSysTenantQuota
CREATE TABLE IF NOT EXISTS sys_tenant_quota (
  tenant_id BIGINT NOT NULL,
  quota_key VARCHAR(128) NOT NULL,
  limit_value BIGINT NOT NULL,
  used_value BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (tenant_id, quota_key)
)

-- name: NewPluginRepositoryCreateSysOutbox
CREATE TABLE IF NOT EXISTS sys_outbox (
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
)

-- name: NewPluginRepositoryAlterSysOutbox
ALTER TABLE sys_outbox ADD COLUMN IF NOT EXISTS attempts INT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysOutbox2
ALTER TABLE sys_outbox ADD COLUMN IF NOT EXISTS last_error VARCHAR(1000) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryAlterSysOutbox3
ALTER TABLE sys_outbox ADD COLUMN IF NOT EXISTS available_at TIMESTAMPTZ NOT NULL DEFAULT NOW()

-- name: NewPluginRepositoryAlterSysOutbox4
ALTER TABLE sys_outbox ADD COLUMN IF NOT EXISTS sent_at TIMESTAMPTZ NULL

-- name: NewPluginRepositoryCreateSysTenantImpersonation
CREATE TABLE IF NOT EXISTS sys_tenant_impersonation (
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
)

-- name: NewPluginRepositoryAlterSysRefreshToken
ALTER TABLE sys_refresh_token ADD COLUMN IF NOT EXISTS tenant_id BIGINT NULL

-- name: NewPluginRepositoryAlterSysUserRole
ALTER TABLE sys_user_role ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysUserPosition
ALTER TABLE sys_user_position ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysRoleDepartment
ALTER TABLE sys_role_department ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysRoleMenu
ALTER TABLE sys_role_menu ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysFile
ALTER TABLE sys_file ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysFile2
ALTER TABLE sys_file ADD COLUMN IF NOT EXISTS quota_consumed BOOLEAN NOT NULL DEFAULT FALSE

-- name: NewPluginRepositoryAlterSysFileReference
ALTER TABLE sys_file_reference ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysNotice2
ALTER TABLE sys_notice ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysNoticeRead
ALTER TABLE sys_notice_read ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysNotification
ALTER TABLE sys_notification ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryAlterSysOperationLog
ALTER TABLE sys_operation_log ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL

-- name: NewPluginRepositoryExec
DO $$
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
$$

-- name: NewPluginRepositoryExecColumns12
DO $$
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
END $$

-- name: NewPluginRepositoryDrop
DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_config

-- name: NewPluginRepositoryDrop2
DROP TRIGGER IF EXISTS trg_fill_config_tenant_id ON sys_config

-- name: NewPluginRepositoryDropAppFillConfigTenantId
DROP FUNCTION IF EXISTS app_fill_config_tenant_id()

-- name: NewPluginRepositoryCreateSysTenantConfig
CREATE TABLE IF NOT EXISTS sys_tenant_config (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  config_group VARCHAR(64) NOT NULL,
  config_key VARCHAR(128) NOT NULL,
  config_value TEXT NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  CONSTRAINT uk_tenant_config_key UNIQUE (tenant_id, config_key)
)

-- name: NewPluginRepositoryCreateIdxTenantConfigTenant
CREATE INDEX IF NOT EXISTS idx_tenant_config_tenant ON sys_tenant_config (tenant_id)

-- name: NewPluginRepositoryAlterSysConfigLog
ALTER TABLE sys_config_log ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryCreateIdxConfigLogTenantCreated
CREATE INDEX IF NOT EXISTS idx_config_log_tenant_created
  ON sys_config_log (tenant_id, created_at DESC, id DESC)

-- name: NewPluginRepositoryAlterSysConfigLog2
ALTER TABLE sys_config_log ENABLE ROW LEVEL SECURITY

-- name: NewPluginRepositoryAlterSysConfigLog3
ALTER TABLE sys_config_log FORCE ROW LEVEL SECURITY

-- name: NewPluginRepositoryDrop3
DROP POLICY IF EXISTS tenant_isolation ON sys_config_log

-- name: NewPluginRepositoryCreate
CREATE POLICY tenant_isolation ON sys_config_log
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())

-- name: NewPluginRepositoryAlterSysConfig
ALTER TABLE sys_config ADD COLUMN IF NOT EXISTS tenant_overridable BOOLEAN NOT NULL DEFAULT FALSE

-- name: NewPluginRepositoryUpdateSysConfig2
UPDATE sys_config SET tenant_overridable = FALSE
WHERE config_key IN (
  'security.inviteTtlHours',
  'system.scheduledPurgeDays',
  'mail.invite.baseUrl'
)
  AND tenant_overridable = TRUE

-- name: NewPluginRepositoryUpdateSysConfig3
UPDATE sys_config SET tenant_overridable = TRUE
WHERE config_key IN (
  'system.dateTimeFormat',
  'system.companyName',
  'system.companySiteLink',
  'system.copyright',
  'system.icp',
  'system.icpLink',
  'notice.revokeWindowMinutes'
)
  AND tenant_overridable = FALSE

-- name: NewPluginRepositoryDeleteSysTenantConfig
DELETE FROM sys_tenant_config
WHERE config_key IN (
  'security.inviteTtlHours',
  'system.scheduledPurgeDays',
  'mail.invite.baseUrl'
)

-- name: NewPluginRepositoryAlterSysTenant5
ALTER TABLE sys_tenant DROP CONSTRAINT IF EXISTS uk_tenant_code

-- name: NewPluginRepositoryDropUkTenantCode
DROP INDEX IF EXISTS uk_tenant_code

-- name: NewPluginRepositoryCreateUkTenantCode
CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_code ON sys_tenant (code) WHERE deleted_at IS NULL

-- name: NewPluginRepositoryCreateUkPlanCode
CREATE UNIQUE INDEX IF NOT EXISTS uk_plan_code ON sys_plan (code)

-- name: NewPluginRepositoryCreateUkPlanEntitlement
CREATE UNIQUE INDEX IF NOT EXISTS uk_plan_entitlement ON sys_plan_entitlement (plan_id, entitlement_key)

-- name: NewPluginRepositoryDropUkTenantSubscriptionActive
DROP INDEX IF EXISTS uk_tenant_subscription_active

-- name: NewPluginRepositoryCreateUkTenantSubscriptionOpen
CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_subscription_open ON sys_tenant_subscription (tenant_id) WHERE status IN ('trial', 'active', 'overdue')

-- name: NewPluginRepositoryCreateIdxTenantMemberUser
CREATE INDEX IF NOT EXISTS idx_tenant_member_user ON sys_tenant_member (user_id)

-- name: NewPluginRepositoryCreateIdxOutboxPending
CREATE INDEX IF NOT EXISTS idx_outbox_pending ON sys_outbox (status, id)

-- name: NewPluginRepositoryCreateIdxTenantImpersonationOpen
CREATE INDEX IF NOT EXISTS idx_tenant_impersonation_open ON sys_tenant_impersonation (tenant_id, actor_user_id) WHERE ended_at IS NULL

-- name: NewPluginRepositoryInsertSysPlan
INSERT INTO sys_plan (id, code, name, remark, enabled, sort)
SELECT 1, 'free', '免费版', '平台内置免费套餐', TRUE, 0
WHERE NOT EXISTS (SELECT 1 FROM sys_plan WHERE id = 1 OR code = 'free')

-- name: NewPluginRepositoryInsertSysPlanEntitlement
INSERT INTO sys_plan_entitlement (plan_id, entitlement_key, entitlement_value)
SELECT p.id, 'quota.seats', '100'
FROM sys_plan p
WHERE p.code = 'free'
  AND NOT EXISTS (
    SELECT 1 FROM sys_plan_entitlement e
    WHERE e.plan_id = p.id AND e.entitlement_key = 'quota.seats'
  )

-- name: NewPluginRepositoryInsertSysTenant
INSERT INTO sys_tenant (id, code, name, enabled, slug)
SELECT 1, 'default', '默认租户', TRUE, 'default'
WHERE NOT EXISTS (SELECT 1 FROM sys_tenant WHERE id = 1 OR code = 'default')

-- name: NewPluginRepositoryExecSysTenant
DO $$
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
$$

-- name: NewPluginRepositoryAlterSysTenant6
ALTER TABLE sys_tenant DROP CONSTRAINT IF EXISTS uk_tenant_slug

-- name: NewPluginRepositoryDropUkTenantSlug
DROP INDEX IF EXISTS uk_tenant_slug

-- name: NewPluginRepositoryCreateUkTenantSlug
CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_slug ON sys_tenant (slug) WHERE deleted_at IS NULL AND slug <> ''

-- name: NewPluginRepositoryCreateSysTenantDomain
CREATE TABLE IF NOT EXISTS sys_tenant_domain (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  host VARCHAR(255) NOT NULL,
  verified_at TIMESTAMPTZ NULL,
  is_primary BOOLEAN NOT NULL DEFAULT FALSE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0
)

-- name: NewPluginRepositoryCreateUkTenantDomainHost
CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_domain_host ON sys_tenant_domain (host)

-- name: NewPluginRepositoryCreateIdxTenantDomainTenant
CREATE INDEX IF NOT EXISTS idx_tenant_domain_tenant ON sys_tenant_domain (tenant_id)

-- name: NewPluginRepositoryCreateIdxJobLogUnfinished
CREATE INDEX IF NOT EXISTS idx_job_log_unfinished ON sys_scheduled_job_log (started_at) WHERE finished_at IS NULL

-- name: NewPluginRepositoryInsertSysTenantSubscription
INSERT INTO sys_tenant_subscription (tenant_id, plan_id, status)
SELECT t.id, p.id, 'active'
FROM sys_tenant t
CROSS JOIN sys_plan p
WHERE t.id = 1 AND p.code = 'free'
  AND NOT EXISTS (
    SELECT 1 FROM sys_tenant_subscription s
    WHERE s.tenant_id = t.id AND s.status IN ('trial', 'active', 'overdue')
  )

-- name: NewPluginRepositoryDeleteSysTenantMember
DELETE FROM sys_tenant_member m
USING sys_user u
WHERE m.user_id = u.id AND u.deleted_at IS NOT NULL

-- name: NewPluginRepositoryCreateAppGuardDeletedUserMembership
CREATE OR REPLACE FUNCTION app_guard_deleted_user_membership()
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
$$

-- name: NewPluginRepositoryDrop4
DROP TRIGGER IF EXISTS trg_guard_deleted_user_membership ON sys_tenant_member

-- name: NewPluginRepositoryCreateON
CREATE TRIGGER trg_guard_deleted_user_membership
  BEFORE INSERT OR UPDATE ON sys_tenant_member
  FOR EACH ROW EXECUTE FUNCTION app_guard_deleted_user_membership()

-- name: NewPluginRepositoryInsertSysTenantMember
INSERT INTO sys_tenant_member (
  tenant_id, user_id, department_id, is_tenant_admin, is_platform_operator
)
SELECT 1, u.id, NULL::bigint, u.is_super_admin, u.is_super_admin
FROM sys_user u
WHERE u.deleted_at IS NULL
ON CONFLICT (tenant_id, user_id) DO NOTHING

-- name: NewPluginRepositoryUpdateSysTenantQuota
UPDATE sys_tenant_quota q
SET used_value = (SELECT COUNT(*) FROM sys_tenant_member m WHERE m.tenant_id = 1),
    updated_at = NOW()
WHERE q.tenant_id = 1 AND q.quota_key = 'seats'

-- name: NewPluginRepositoryCreateSysPlatformOperator
CREATE TABLE IF NOT EXISTS sys_platform_operator (
  user_id BIGINT PRIMARY KEY,
  granted_by BIGINT NOT NULL DEFAULT 0,
  note VARCHAR(255) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)

-- name: NewPluginRepositoryInsertSysPlatformOperator
INSERT INTO sys_platform_operator (user_id, note)
SELECT m.user_id, 'migrated from sys_tenant_member.is_platform_operator'
FROM sys_tenant_member m
WHERE m.is_platform_operator
ON CONFLICT (user_id) DO NOTHING

-- name: NewPluginRepositoryInsertSysPlatformOperator2
INSERT INTO sys_platform_operator (user_id, note)
SELECT u.id, 'migrated from sys_user.is_super_admin'
FROM sys_user u
WHERE u.is_super_admin AND u.deleted_at IS NULL
ON CONFLICT (user_id) DO NOTHING

-- name: NewPluginRepositoryCreateSysTenantInvite
CREATE TABLE IF NOT EXISTS sys_tenant_invite (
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
)

-- name: NewPluginRepositoryCreateUkTenantInviteToken
CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_invite_token ON sys_tenant_invite (token_hash)

-- name: NewPluginRepositoryCreateIdxTenantInviteTenant
CREATE INDEX IF NOT EXISTS idx_tenant_invite_tenant ON sys_tenant_invite (tenant_id, id DESC)

-- name: NewPluginRepositoryCreateUkTenantInvitePendingEmail
CREATE UNIQUE INDEX IF NOT EXISTS uk_tenant_invite_pending_email
  ON sys_tenant_invite (tenant_id, lower(email))
  WHERE status = 'pending' AND email <> ''

-- name: NewPluginRepositoryAlterSysTenantInvite
ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS delivery_status VARCHAR(16) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryAlterSysTenantInvite2
ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS delivered_at TIMESTAMPTZ NULL

-- name: NewPluginRepositoryAlterSysTenantInvite3
ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS delivery_error VARCHAR(500) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryAlterSysTenantInvite4
ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS invited_user_id BIGINT NULL

-- name: NewPluginRepositoryCreateIdxTenantInvitePendingUser
CREATE INDEX IF NOT EXISTS idx_tenant_invite_pending_user
  ON sys_tenant_invite (tenant_id, invited_user_id)
  WHERE status = 'pending' AND invited_user_id IS NOT NULL

-- name: NewPluginRepositoryAlterSysTenantInvite5
ALTER TABLE sys_tenant_invite
  ADD COLUMN IF NOT EXISTS position_ids BIGINT[] NOT NULL DEFAULT '{}'::bigint[]

-- name: NewPluginRepositoryInsertSysRole
INSERT INTO sys_role (tenant_id, code, name, data_scope, sort, enabled, is_system, remark)
SELECT DISTINCT m.tenant_id, 'tenant_admin', '租户管理员', 0, 0, TRUE, TRUE, '租户内置管理员角色'
FROM sys_tenant_member m
WHERE m.is_tenant_admin = TRUE
  AND NOT EXISTS (
    SELECT 1
    FROM sys_role r
    WHERE r.tenant_id = m.tenant_id
      AND r.code = 'tenant_admin'
      AND r.deleted_at IS NULL
  )

-- name: NewPluginRepositoryInsertSysUserRole
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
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
  )

-- name: NewPluginRepositoryCreateSysMailLog
CREATE TABLE IF NOT EXISTS sys_mail_log (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL DEFAULT 0,
  source VARCHAR(32) NOT NULL DEFAULT '',
  recipient VARCHAR(255) NOT NULL DEFAULT '',
  subject VARCHAR(255) NOT NULL DEFAULT '',
  content TEXT NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'sent',
  error VARCHAR(1000) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)

-- name: NewPluginRepositoryAlterSysMailLog
ALTER TABLE sys_mail_log ADD COLUMN IF NOT EXISTS content TEXT NOT NULL DEFAULT ''

-- name: NewPluginRepositoryCreateIdxMailLogTenantCreated
CREATE INDEX IF NOT EXISTS idx_mail_log_tenant_created
  ON sys_mail_log (tenant_id, created_at DESC, id DESC)

-- name: NewPluginRepositoryCreateIdxMailLogCreated
CREATE INDEX IF NOT EXISTS idx_mail_log_created
  ON sys_mail_log (created_at DESC, id DESC)

-- name: NewPluginRepositoryAlterSysMailLog2
ALTER TABLE sys_mail_log ENABLE ROW LEVEL SECURITY

-- name: NewPluginRepositoryAlterSysMailLog3
ALTER TABLE sys_mail_log FORCE ROW LEVEL SECURITY

-- name: NewPluginRepositoryDrop5
DROP POLICY IF EXISTS tenant_isolation ON sys_mail_log

-- name: NewPluginRepositoryCreate2
CREATE POLICY tenant_isolation ON sys_mail_log
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())

-- name: NewPluginRepositoryCreateSysPageView
CREATE TABLE IF NOT EXISTS sys_page_view (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL DEFAULT 0,
  user_id BIGINT NOT NULL,
  path VARCHAR(500) NOT NULL DEFAULT '',
  ip VARCHAR(64) NOT NULL DEFAULT '',
  user_agent VARCHAR(1000) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)

-- name: NewPluginRepositoryCreateIdxPageViewTenantCreated
CREATE INDEX IF NOT EXISTS idx_page_view_tenant_created
  ON sys_page_view (tenant_id, created_at DESC, id DESC)

-- name: NewPluginRepositoryCreateIdxPageViewTenantCreatedUser
CREATE INDEX IF NOT EXISTS idx_page_view_tenant_created_user
  ON sys_page_view (tenant_id, created_at, user_id)

-- name: NewPluginRepositoryAlterSysPageView
ALTER TABLE sys_page_view ENABLE ROW LEVEL SECURITY

-- name: NewPluginRepositoryAlterSysPageView2
ALTER TABLE sys_page_view FORCE ROW LEVEL SECURITY

-- name: NewPluginRepositoryDrop6
DROP POLICY IF EXISTS tenant_isolation ON sys_page_view

-- name: NewPluginRepositoryCreate3
CREATE POLICY tenant_isolation ON sys_page_view
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())

-- name: NewPluginRepositoryInsertSysConfig4
INSERT INTO sys_config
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
)

-- name: NewPluginRepositoryDeleteSysConfig3
DELETE FROM sys_config WHERE config_key IN (
  'mail.smtp.enabled', 'mail.smtp.from', 'mail.smtp.fromName', 'mail.invite.baseUrl'
)

-- name: NewPluginRepositoryInsertSysConfig5
INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, remark)
SELECT
  'notice', 'notice.revokeWindowMinutes', 'config.label.notice_revokeWindowMinutes', 'number',
  '5', '5', 'config.desc.notice_revokeWindowMinutes'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config WHERE config_key = 'notice.revokeWindowMinutes'
)

-- name: NewPluginRepositoryUpdateSysConfig4
UPDATE sys_config SET tenant_overridable = TRUE
WHERE config_key = 'notice.revokeWindowMinutes' AND tenant_overridable = FALSE

-- name: NewPluginRepositoryCreateUkDepartmentTenantId
CREATE UNIQUE INDEX IF NOT EXISTS uk_department_tenant_id ON sys_department (tenant_id, id)

-- name: NewPluginRepositoryExecSysTenantInvite
DO $$
BEGIN
  ALTER TABLE sys_tenant_invite
    ADD CONSTRAINT fk_tenant_invite_department
    FOREIGN KEY (tenant_id, department_id) REFERENCES sys_department (tenant_id, id)
    DEFERRABLE INITIALLY DEFERRED;
EXCEPTION
  WHEN duplicate_object THEN NULL;
END
$$

-- name: NewPluginRepositoryAlterSysPlan
ALTER TABLE sys_plan ADD COLUMN IF NOT EXISTS version INT NOT NULL DEFAULT 1

-- name: NewPluginRepositoryCreateSysPlanVersion
CREATE TABLE IF NOT EXISTS sys_plan_version (
  id BIGSERIAL PRIMARY KEY,
  plan_id BIGINT NOT NULL,
  version INT NOT NULL,
  snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
  created_by BIGINT NOT NULL DEFAULT 0,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)

-- name: NewPluginRepositoryCreateUkPlanVersion
CREATE UNIQUE INDEX IF NOT EXISTS uk_plan_version ON sys_plan_version (plan_id, version)

-- name: NewPluginRepositoryCreateIdxPlanVersionPlan
CREATE INDEX IF NOT EXISTS idx_plan_version_plan ON sys_plan_version (plan_id, version DESC)

-- name: NewPluginRepositoryAlterSysTenantSubscription3
ALTER TABLE sys_tenant_subscription ADD COLUMN IF NOT EXISTS plan_version_id BIGINT NULL

-- name: NewPluginRepositoryAlterSysTenantSubscription4
ALTER TABLE sys_tenant_subscription ADD COLUMN IF NOT EXISTS plan_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb

-- name: NewPluginRepositoryInsertSysPlanVersion
INSERT INTO sys_plan_version (plan_id, version, snapshot)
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
)

-- name: NewPluginRepositoryUpdateSysTenantSubscription
UPDATE sys_tenant_subscription s
SET plan_version_id = v.id,
    plan_snapshot = v.snapshot
FROM sys_plan_version v
WHERE v.plan_id = s.plan_id
  AND s.plan_snapshot = '{}'::jsonb
  AND v.version = (SELECT MAX(v2.version) FROM sys_plan_version v2 WHERE v2.plan_id = s.plan_id)

-- name: NewPluginRepositoryCreateIdxUsageCounterTenant
CREATE INDEX IF NOT EXISTS idx_usage_counter_tenant ON sys_usage_counter (tenant_id, quota_key, period_key)

-- name: NewPluginRepositoryDropSysPaymentEvent
DROP TABLE IF EXISTS sys_payment_event CASCADE

-- name: NewPluginRepositoryDropSysInvoice
DROP TABLE IF EXISTS sys_invoice CASCADE

-- name: NewPluginRepositoryDropSysTenantEntitlement
DROP TABLE IF EXISTS sys_tenant_entitlement CASCADE

-- name: NewPluginRepositoryUpdateSysMenu
UPDATE sys_menu SET deleted_at = NOW(), updated_at = NOW() WHERE code = 'platform_invoices' AND deleted_at IS NULL

-- name: NewPluginRepositoryDeleteSysTranslation
DELETE FROM sys_translation WHERE code = 'menu.platform_invoices'

-- name: NewPluginRepositoryUpdateSysTenantQuota2
UPDATE sys_tenant_quota q
SET used_value = m.total, updated_at = NOW()
FROM (
  SELECT tenant_id, COUNT(*) AS total
  FROM sys_tenant_member
  WHERE enabled = TRUE
  GROUP BY tenant_id
) m
WHERE q.quota_key = 'seats'
  AND q.tenant_id = m.tenant_id
  AND q.used_value <> m.total

-- name: NewPluginRepositoryExecAppFillTenantId
DO $$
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
$$

-- name: NewPluginRepositoryDrop7
DROP TRIGGER IF EXISTS trg_fill_tenant_id ON sys_config

-- name: NewPluginRepositoryDrop8
DROP TRIGGER IF EXISTS trg_fill_config_tenant_id ON sys_config

-- name: NewPluginRepositoryDrop9
DROP POLICY IF EXISTS tenant_isolation ON sys_config

-- name: NewPluginRepositoryAlterSysConfig2
ALTER TABLE sys_config NO FORCE ROW LEVEL SECURITY

-- name: NewPluginRepositoryAlterSysConfig3
ALTER TABLE sys_config DISABLE ROW LEVEL SECURITY

-- name: NewPluginRepositoryAlterSysTenant7
ALTER TABLE sys_tenant ENABLE ROW LEVEL SECURITY

-- name: NewPluginRepositoryAlterSysTenant8
ALTER TABLE sys_tenant FORCE ROW LEVEL SECURITY

-- name: NewPluginRepositoryDrop10
DROP POLICY IF EXISTS tenant_isolation ON sys_tenant

-- name: NewPluginRepositoryCreate4
CREATE POLICY tenant_isolation ON sys_tenant USING (app_rls_bypass() OR id = app_current_tenant_id()) WITH CHECK (app_rls_bypass() OR id = app_current_tenant_id())

-- name: NewPluginRepositoryInsertSysMenu
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT 0, 'directory', '平台管理', 'platform', '/platform', '', '/platform/tenants', 'lucide:building-2', 70, TRUE, ''
WHERE NOT EXISTS (
  SELECT 1 FROM sys_menu WHERE code = 'platform' AND deleted_at IS NULL
)

-- name: NewPluginRepositoryInsertSysMenu2
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '租户管理', 'platform_tenants', '/platform/tenants', '/platform/tenants/index', '', 'lucide:building', 71, TRUE, ''
FROM sys_menu p
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'platform_tenants' AND deleted_at IS NULL
  )

-- name: NewPluginRepositoryInsertSysMenu3
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '套餐管理', 'platform_plans', '/platform/plans', '/platform/plans/index', '', 'lucide:package', 72, TRUE, ''
FROM sys_menu p
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'platform_plans' AND deleted_at IS NULL
  )

-- name: NewPluginRepositoryInsertSysMenu4
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, visible, plugin_id)
SELECT p.id, 'page', '执行日志', 'system_job_log', '/platform/job-logs', '/system/job/log/index', '', 'lucide:scroll-text', 80, TRUE, FALSE, ''
FROM sys_menu p
WHERE p.code = 'platform' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_job_log' AND deleted_at IS NULL
  )

-- name: NewPluginRepositoryInsertSysMenu5
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '成员管理', 'system_member', '/settings/members', '/system/member/index', '', 'lucide:users-round', 21, TRUE, ''
FROM sys_menu p
WHERE p.code = 'settings' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_member' AND deleted_at IS NULL
  )

-- name: NewPluginRepositoryUpdateSysMenu2
UPDATE sys_menu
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
  )

-- name: NewPluginRepositoryInsertSysRoleMenu
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_member' AND deleted_at IS NULL
ON CONFLICT DO NOTHING

-- name: NewPluginRepositoryInsertSysMenu6
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '邀请记录', 'system_invite', '/operations/invites', '/system/invite/index', '', 'lucide:mail', 50, TRUE, ''
FROM sys_menu p
WHERE p.code = 'operations' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_invite' AND deleted_at IS NULL
  )

-- name: NewPluginRepositoryUpdateSysMenu3
UPDATE sys_menu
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
  )

-- name: NewPluginRepositoryInsertSysRoleMenu2
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_invite' AND deleted_at IS NULL
ON CONFLICT DO NOTHING

-- name: NewPluginRepositoryInsertSysMenu7
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '邮件日志', 'system_mail_log',
       '/operations/mail-logs', '/system/mail-log/index', '', 'lucide:mail-check', 51, TRUE, ''
FROM sys_menu p
WHERE p.code = 'operations' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_mail_log' AND deleted_at IS NULL
  )

-- name: NewPluginRepositoryUpdateSysMenu4
UPDATE sys_menu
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
  )

-- name: NewPluginRepositoryInsertSysRoleMenu3
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_mail_log' AND deleted_at IS NULL
ON CONFLICT DO NOTHING

-- name: NewPluginRepositoryInsertSysMenu8
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT p.id, 'page', '租户设置', 'system_tenant_config',
       '/settings/tenant-config', '/system/tenant-config/index', '', 'lucide:sliders-vertical', 28, TRUE, ''
FROM sys_menu p
WHERE p.code = 'settings' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_tenant_config' AND deleted_at IS NULL
  )

-- name: NewPluginRepositoryUpdateSysMenu5
UPDATE sys_menu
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
  )

-- name: NewPluginRepositoryInsertSysRoleMenu4
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'system_tenant_config' AND deleted_at IS NULL
ON CONFLICT DO NOTHING

-- name: NewPluginRepositoryUpdateSysMenu6
UPDATE sys_menu
SET redirect = '/settings/members', updated_at = NOW()
WHERE code = 'settings'
  AND deleted_at IS NULL
  AND redirect IS DISTINCT FROM '/settings/members'

-- name: NewPluginRepositoryInsertSysTranslation
INSERT INTO sys_translation (code, lang, value)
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
)

-- name: NewPluginRepositoryCreateUkDepartmentTenantId2
CREATE UNIQUE INDEX IF NOT EXISTS uk_department_tenant_id ON sys_department (tenant_id, id)

-- name: NewPluginRepositoryCreateUkPositionTenantId
CREATE UNIQUE INDEX IF NOT EXISTS uk_position_tenant_id ON sys_position (tenant_id, id)

-- name: NewPluginRepositoryCreateUkRoleTenantId
CREATE UNIQUE INDEX IF NOT EXISTS uk_role_tenant_id ON sys_role (tenant_id, id)

-- name: NewPluginRepositoryCreateUkFileTenantId
CREATE UNIQUE INDEX IF NOT EXISTS uk_file_tenant_id ON sys_file (tenant_id, id)

-- name: NewPluginRepositoryCreateUkNoticeTenantId
CREATE UNIQUE INDEX IF NOT EXISTS uk_notice_tenant_id ON sys_notice (tenant_id, id)

-- name: NewPluginRepositoryDeleteSysUserRole
DELETE FROM sys_user_role ur
WHERE NOT EXISTS (SELECT 1 FROM sys_role r WHERE r.id = ur.role_id AND r.tenant_id = ur.tenant_id)

-- name: NewPluginRepositoryDeleteSysUserPosition
DELETE FROM sys_user_position up
WHERE NOT EXISTS (SELECT 1 FROM sys_position p WHERE p.id = up.position_id AND p.tenant_id = up.tenant_id)

-- name: NewPluginRepositoryDeleteSysRoleDepartment
DELETE FROM sys_role_department rd
WHERE NOT EXISTS (SELECT 1 FROM sys_department d WHERE d.id = rd.department_id AND d.tenant_id = rd.tenant_id)

-- name: NewPluginRepositoryDeleteSysFileReference
DELETE FROM sys_file_reference fr
WHERE NOT EXISTS (SELECT 1 FROM sys_file f WHERE f.id = fr.file_id AND f.tenant_id = fr.tenant_id)

-- name: NewPluginRepositoryDeleteSysNoticeRead
DELETE FROM sys_notice_read nr
WHERE NOT EXISTS (SELECT 1 FROM sys_notice n WHERE n.id = nr.notice_id AND n.tenant_id = nr.tenant_id)

-- name: NewPluginRepositoryDeleteSysScheduledJobLog
DELETE FROM sys_scheduled_job_log jl
WHERE NOT EXISTS (SELECT 1 FROM sys_scheduled_job j WHERE j.id = jl.job_id)

-- name: NewPluginRepositoryExecSysUserRole
DO $$
BEGIN
  ALTER TABLE sys_user_role ADD CONSTRAINT fk_user_role_role_tenant
    FOREIGN KEY (tenant_id, role_id) REFERENCES sys_role (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryExecSysUserPosition
DO $$
BEGIN
  ALTER TABLE sys_user_position ADD CONSTRAINT fk_user_position_position_tenant
    FOREIGN KEY (tenant_id, position_id) REFERENCES sys_position (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryExecSysRoleDepartment
DO $$
BEGIN
  ALTER TABLE sys_role_department ADD CONSTRAINT fk_role_department_department_tenant
    FOREIGN KEY (tenant_id, department_id) REFERENCES sys_department (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryExecSysDictItem
DO $$
BEGIN
  ALTER TABLE sys_dict_item ADD CONSTRAINT fk_dict_item_type
    FOREIGN KEY (dict_type_id) REFERENCES sys_dict_type (id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryExecSysFileReference
DO $$
BEGIN
  ALTER TABLE sys_file_reference ADD CONSTRAINT fk_file_reference_file_tenant
    FOREIGN KEY (tenant_id, file_id) REFERENCES sys_file (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryExecSysNoticeRead
DO $$
BEGIN
  ALTER TABLE sys_notice_read ADD CONSTRAINT fk_notice_read_notice_tenant
    FOREIGN KEY (tenant_id, notice_id) REFERENCES sys_notice (tenant_id, id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryExecSysScheduledJobLog
DO $$
BEGIN
  ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS fk_job_log_job_tenant;
  ALTER TABLE sys_scheduled_job_log ADD CONSTRAINT fk_job_log_job
    FOREIGN KEY (job_id) REFERENCES sys_scheduled_job (id) ON DELETE CASCADE;
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryCreateUkUserEmail
CREATE UNIQUE INDEX IF NOT EXISTS uk_user_email ON sys_user (lower(email)) WHERE email <> '' AND deleted_at IS NULL

-- name: NewPluginRepositoryCreateUkUserMobile
CREATE UNIQUE INDEX IF NOT EXISTS uk_user_mobile ON sys_user (mobile) WHERE mobile <> '' AND deleted_at IS NULL

-- name: NewPluginRepositoryExecSysUser
DO $$
BEGIN
  ALTER TABLE sys_user ADD CONSTRAINT ck_sys_user_gender CHECK (gender IN (0,1,2));
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryExecSysOutbox
DO $$
BEGIN
  ALTER TABLE sys_outbox DROP CONSTRAINT IF EXISTS ck_sys_outbox_status;
  ALTER TABLE sys_outbox ADD CONSTRAINT ck_sys_outbox_status
    CHECK (status IN ('pending', 'sent', 'dead', 'processing'));
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryExecSysTenantQuota
DO $$
BEGIN
  ALTER TABLE sys_tenant_quota ADD CONSTRAINT ck_sys_tenant_quota_limit CHECK (limit_value >= 0);
EXCEPTION WHEN duplicate_object THEN NULL; END $$

-- name: NewPluginRepositoryDropIdxDepartmentDeleted
DROP INDEX IF EXISTS idx_department_deleted

-- name: NewPluginRepositoryDropIdxPositionDeleted
DROP INDEX IF EXISTS idx_position_deleted

-- name: NewPluginRepositoryDropIdxUserDeleted
DROP INDEX IF EXISTS idx_user_deleted

-- name: NewPluginRepositoryDropIdxRoleDeleted
DROP INDEX IF EXISTS idx_role_deleted

-- name: NewPluginRepositoryDropIdxMenuDeleted
DROP INDEX IF EXISTS idx_menu_deleted

-- name: NewPluginRepositoryDropIdxDictTypeDeleted
DROP INDEX IF EXISTS idx_dict_type_deleted

-- name: NewPluginRepositoryDropIdxDictItemDeleted
DROP INDEX IF EXISTS idx_dict_item_deleted

-- name: NewPluginRepositoryDropIdxAuthProviderDeleted
DROP INDEX IF EXISTS idx_auth_provider_deleted

-- name: NewPluginRepositoryDropIdxStorageDeleted
DROP INDEX IF EXISTS idx_storage_deleted

-- name: NewPluginRepositoryDropIdxFileDeleted
DROP INDEX IF EXISTS idx_file_deleted

-- name: NewPluginRepositoryDropIdxNoticeDeleted
DROP INDEX IF EXISTS idx_notice_deleted

-- name: NewPluginRepositoryDropIdxScheduledJobDeleted
DROP INDEX IF EXISTS idx_scheduled_job_deleted

-- name: NewPluginRepositoryCreateIdxNotificationTenantUser
CREATE INDEX IF NOT EXISTS idx_notification_tenant_user ON sys_notification (tenant_id, user_id, created_at DESC)

-- name: NewPluginRepositoryCreateIdxOperationLogTenantCreated
CREATE INDEX IF NOT EXISTS idx_operation_log_tenant_created ON sys_operation_log (tenant_id, created_at DESC)

-- name: NewPluginRepositoryCreateIdxLoginLogTenantCreated
CREATE INDEX IF NOT EXISTS idx_login_log_tenant_created ON sys_login_log (tenant_id, created_at DESC, id DESC)

-- name: NewPluginRepositoryCreateIdxNoticeTenantStatus
CREATE INDEX IF NOT EXISTS idx_notice_tenant_status ON sys_notice (tenant_id, status, publish_at)

-- name: NewPluginRepositoryCreateIdxFileTenantCreated
CREATE INDEX IF NOT EXISTS idx_file_tenant_created ON sys_file (tenant_id, created_at DESC)

-- name: NewPluginRepositoryDropIdxJobLogTenantJob
DROP INDEX IF EXISTS idx_job_log_tenant_job

-- name: NewPluginRepositoryCreateIdxJobLogJob
CREATE INDEX IF NOT EXISTS idx_job_log_job ON sys_scheduled_job_log (job_id, started_at)

-- name: NewPluginRepositoryCreateIdxFileReferenceTenantBusiness
CREATE INDEX IF NOT EXISTS idx_file_reference_tenant_business ON sys_file_reference (tenant_id, business_type, business_id)

-- name: NewPluginRepositoryDropIdxNotificationUserCreated
DROP INDEX IF EXISTS idx_notification_user_created

-- name: NewPluginRepositoryDropIdxFileReferenceBusiness
DROP INDEX IF EXISTS idx_file_reference_business

-- name: NewPluginRepositoryCreateAppTouchUpdatedAt
CREATE OR REPLACE FUNCTION app_touch_updated_at()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF NEW.updated_at IS NOT DISTINCT FROM OLD.updated_at THEN
    NEW.updated_at := NOW();
  END IF;
  RETURN NEW;
END;
$$

-- name: NewPluginRepositoryExecPgClass
DO $$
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
END $$

-- name: NewPluginRepositoryAlterSysTenantInvite6
ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ NULL

-- name: NewPluginRepositoryAlterSysTenantInvite7
ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()

-- name: NewPluginRepositoryExecColumns13
DO $$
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
END $$

-- name: NewPluginRepositoryCreateSysTranslationHiddenCode
CREATE TABLE IF NOT EXISTS sys_translation_hidden_code (
  code VARCHAR(255) PRIMARY KEY,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)

-- name: NewPluginRepositoryDeleteSysTranslationHiddenCode
DELETE FROM sys_translation_hidden_code h
  WHERE EXISTS (SELECT 1 FROM sys_translation t WHERE t.code = h.code)

-- name: NewPluginRepositoryCreateSysTranslateCache
CREATE TABLE IF NOT EXISTS sys_translate_cache (
  cache_key VARCHAR(32) PRIMARY KEY,
  source_lang VARCHAR(16) NOT NULL,
  target_lang VARCHAR(16) NOT NULL,
  source_text TEXT NOT NULL,
  result_text TEXT NOT NULL,
  provider VARCHAR(32) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  expires_at TIMESTAMPTZ NOT NULL
)

-- name: NewPluginRepositoryCreateIdxTranslateCacheExpires
CREATE INDEX IF NOT EXISTS idx_translate_cache_expires
  ON sys_translate_cache (expires_at)

-- name: NewPluginRepositoryAlterSysDepartment3
ALTER TABLE sys_department ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysDepartment4
ALTER TABLE sys_department ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysPosition3
ALTER TABLE sys_position ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysPosition4
ALTER TABLE sys_position ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysUser4
ALTER TABLE sys_user ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysUser5
ALTER TABLE sys_user ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysRole3
ALTER TABLE sys_role ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysRole4
ALTER TABLE sys_role ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysDictType2
ALTER TABLE sys_dict_type ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysDictType3
ALTER TABLE sys_dict_type ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysDictItem3
ALTER TABLE sys_dict_item ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysDictItem4
ALTER TABLE sys_dict_item ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysConfig4
ALTER TABLE sys_config ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysConfig5
ALTER TABLE sys_config ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysAuthProvider
ALTER TABLE sys_auth_provider ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysAuthProvider2
ALTER TABLE sys_auth_provider ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysStorageConfig
ALTER TABLE sys_storage_config ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysStorageConfig2
ALTER TABLE sys_storage_config ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysStorageConfig3
ALTER TABLE sys_storage_config ADD COLUMN IF NOT EXISTS path_style BOOLEAN NOT NULL DEFAULT FALSE

-- name: NewPluginRepositoryCreateIdxUserAvatarFile
CREATE INDEX IF NOT EXISTS idx_user_avatar_file ON sys_user (avatar_file_id) WHERE avatar_file_id IS NOT NULL

-- name: NewPluginRepositoryAlterSysScheduledJob
ALTER TABLE sys_scheduled_job ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysScheduledJob2
ALTER TABLE sys_scheduled_job ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysTranslation2
ALTER TABLE sys_translation ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysTranslation3
ALTER TABLE sys_translation ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysMenu12
ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysTenantQuota
ALTER TABLE sys_tenant_quota ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysNotice3
ALTER TABLE sys_notice ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysNotice4
ALTER TABLE sys_notice ADD COLUMN IF NOT EXISTS revoked_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryUpdateSysNotice
UPDATE sys_notice SET updated_by = created_by WHERE updated_by = 0 AND created_by > 0

-- name: NewPluginRepositoryAlterSysTenant9
ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysTenant10
ALTER TABLE sys_tenant ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysTenantDomain
ALTER TABLE sys_tenant_domain ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysTenantDomain2
ALTER TABLE sys_tenant_domain ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysTenantMember8
ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysTenantMember9
ALTER TABLE sys_tenant_member ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysPlan2
ALTER TABLE sys_plan ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysPlan3
ALTER TABLE sys_plan ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysPlanEntitlement
ALTER TABLE sys_plan_entitlement ADD COLUMN IF NOT EXISTS created_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysPlanEntitlement2
ALTER TABLE sys_plan_entitlement ADD COLUMN IF NOT EXISTS updated_by BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryAlterSysDepartment5
ALTER TABLE sys_department ADD COLUMN IF NOT EXISTS remark VARCHAR(500) NOT NULL DEFAULT ''

-- name: NewPluginRepositoryExecPgClass2
DO $$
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
END $$

-- name: NewPluginRepositoryDeleteSysRoleMenu
DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu
  WHERE code IN ('ai_creation', 'ai_image', 'ai_video', 'ai_works', 'ai_ops')
)

-- name: NewPluginRepositoryDeleteSysMenu
DELETE FROM sys_menu
  WHERE code IN ('ai_creation', 'ai_image', 'ai_video', 'ai_works', 'ai_ops')

-- name: NewPluginRepositoryDeleteSysRoleMenu2
DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu
  WHERE code = 'system_api_permission' OR code LIKE 'system:api-permission:%'
)

-- name: NewPluginRepositoryDeleteSysMenu2
DELETE FROM sys_menu
  WHERE code = 'system_api_permission' OR code LIKE 'system:api-permission:%'

-- name: NewPluginRepositoryDeleteSysRoleMenu3
DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code = 'system_billing'
)

-- name: NewPluginRepositoryDeleteSysMenu3
DELETE FROM sys_menu WHERE code = 'system_billing'

-- name: NewPluginRepositoryDeleteSysTranslation2
DELETE FROM sys_translation WHERE code = 'menu.system_billing'

-- name: NewPluginRepositoryDeleteSysRoleMenu4
DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu
  WHERE code = 'notify_page' OR code LIKE 'notify:%'
)

-- name: NewPluginRepositoryDeleteSysMenu4
DELETE FROM sys_menu WHERE code = 'notify_page' OR code LIKE 'notify:%'

-- name: NewPluginRepositoryDeleteSysPluginMigration
DELETE FROM sys_plugin_migration WHERE plugin_id = 'notify'

-- name: NewPluginRepositoryDeleteSysPlugin
DELETE FROM sys_plugin WHERE plugin_id = 'notify'

-- name: NewPluginRepositoryDeleteSysRoleMenu5
DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code = 'system_cache'
)

-- name: NewPluginRepositoryDeleteSysMenu5
DELETE FROM sys_menu WHERE code = 'system_cache'

-- name: NewPluginRepositoryDeleteSysTranslation3
DELETE FROM sys_translation WHERE code = 'menu.system_cache'

-- name: NewPluginRepositoryDeleteSysRoleMenu6
DELETE FROM sys_role_menu WHERE menu_id IN (
	  SELECT id FROM sys_menu WHERE code = 'platform_operators'
	)

-- name: NewPluginRepositoryDeleteSysMenu6
DELETE FROM sys_menu WHERE code = 'platform_operators'

-- name: NewPluginRepositoryDeleteSysTranslation4
DELETE FROM sys_translation WHERE code = 'menu.platform_operators'

-- name: NewPluginRepositoryDropSysPlatformOperator
DROP TABLE IF EXISTS sys_platform_operator

-- name: NewPluginRepositoryAlterSysTenantMember10
ALTER TABLE sys_tenant_member DROP COLUMN IF EXISTS is_platform_operator

-- name: NewPluginRepositoryWithSysMenu
WITH RECURSIVE personal AS (
	  SELECT id FROM sys_menu
	  WHERE code IN ('personal', 'profile', 'change_password', 'system_my_message')
	  UNION ALL
	  SELECT child.id FROM sys_menu child
	  INNER JOIN personal parent ON child.parent_id = parent.id
	)
	DELETE FROM sys_role_menu WHERE menu_id IN (SELECT id FROM personal)

-- name: NewPluginRepositoryWithSysMenu2
WITH RECURSIVE personal AS (
	  SELECT id FROM sys_menu
	  WHERE code IN ('personal', 'profile', 'change_password', 'system_my_message')
	  UNION ALL
	  SELECT child.id FROM sys_menu child
	  INNER JOIN personal parent ON child.parent_id = parent.id
	)
	DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM personal)

-- name: NewPluginRepositoryWithSysMenu3
WITH RECURSIVE personal AS (
	  SELECT id FROM sys_menu
	  WHERE code IN ('personal', 'profile', 'change_password', 'system_my_message')
	  UNION ALL
	  SELECT child.id FROM sys_menu child
	  INNER JOIN personal parent ON child.parent_id = parent.id
	)
	DELETE FROM sys_menu WHERE id IN (SELECT id FROM personal)

-- name: NewPluginRepositoryDeleteSysTranslation5
DELETE FROM sys_translation
  WHERE code IN ('menu.personal', 'menu.profile', 'menu.change_password', 'menu.system_my_message')

-- name: NewPluginRepositoryUpdateSysMenu7
UPDATE sys_menu
SET name = '系统管理', updated_at = NOW()
WHERE code = 'settings' AND deleted_at IS NULL AND name <> '系统管理'

-- name: NewPluginRepositoryUpdateSysMenu8
UPDATE sys_menu
SET name = '配置管理', updated_at = NOW()
WHERE code = 'system_config' AND deleted_at IS NULL AND name <> '配置管理'

-- name: NewPluginRepositoryUpdateSysMenu9
UPDATE sys_menu m
SET parent_id = p.id, name = '插件管理', route_path = '/platform/plugins',
    sort = 78, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_plugin' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id OR m.name <> '插件管理'
       OR m.route_path IS DISTINCT FROM '/platform/plugins' OR m.sort <> 78)

-- name: NewPluginRepositoryUpdateSysMenu10
UPDATE sys_menu
SET code = 'operations', name = '运维审计', route_path = '/operations',
    redirect = '/operations/online-users', icon = 'lucide:shield', sort = 50, updated_at = NOW()
WHERE code = 'security' AND deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL
  )

-- name: NewPluginRepositoryUpdateSysMenu11
UPDATE sys_menu
SET code = 'operations', name = '运维审计', route_path = '/operations',
    redirect = '/operations/online-users', icon = 'lucide:shield', sort = 50, updated_at = NOW()
WHERE code = 'ops' AND deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL
  )

-- name: NewPluginRepositoryInsertSysMenu9
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, plugin_id)
SELECT 0, 'directory', '运维审计', 'operations', '/operations', '', '/operations/online-users', 'lucide:shield', 50, TRUE, ''
WHERE NOT EXISTS (
  SELECT 1 FROM sys_menu WHERE code = 'operations' AND deleted_at IS NULL
)

-- name: NewPluginRepositoryUpdateSysMenu12
UPDATE sys_menu
SET name = '运维审计', route_path = '/operations',
    redirect = '/operations/online-users', icon = 'lucide:shield', sort = 50, updated_at = NOW()
WHERE code = 'operations' AND deleted_at IS NULL
  AND (name <> '运维审计' OR route_path <> '/operations'
       OR redirect <> '/operations/online-users' OR icon <> 'lucide:shield' OR sort <> 50)

-- name: NewPluginRepositoryUpdateSysTranslation
UPDATE sys_translation SET code = 'menu.operations', updated_at = NOW()
WHERE code IN ('menu.security', 'menu.ops')
  AND NOT EXISTS (
    SELECT 1 FROM sys_translation t WHERE t.code = 'menu.operations' AND t.lang = sys_translation.lang
  )

-- name: NewPluginRepositoryUpdateSysTranslation2
UPDATE sys_translation SET value = 'Operations & Audit', updated_at = NOW()
WHERE code = 'menu.operations' AND lang = 'en' AND value <> 'Operations & Audit'

-- name: NewPluginRepositoryUpdateSysTranslation3
UPDATE sys_translation SET value = 'System Management', updated_at = NOW()
WHERE code = 'menu.settings' AND lang = 'en' AND value IN ('Settings', 'System Settings')

-- name: NewPluginRepositoryUpdateSysTranslation4
UPDATE sys_translation SET value = 'Configuration', updated_at = NOW()
WHERE code = 'menu.system_config' AND lang = 'en' AND value IN ('Config Parameters', 'Parameters')

-- name: NewPluginRepositoryUpdateSysTranslation5
UPDATE sys_translation SET value = 'Plugins', updated_at = NOW()
WHERE code = 'menu.system_plugin' AND lang = 'en' AND value IN ('Plugin Center', 'Plugins Center')

-- name: NewPluginRepositoryInsertSysTranslation2
INSERT INTO sys_translation (code, lang, value)
SELECT 'menu.operations', 'en', 'Operations & Audit'
WHERE NOT EXISTS (
  SELECT 1 FROM sys_translation t WHERE t.code = 'menu.operations' AND t.lang = 'en'
)

-- name: NewPluginRepositoryUpdateSysMenu13
UPDATE sys_menu m
SET parent_id = p.id, name = '文件管理', route_path = '/settings/files',
    sort = 26, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_file' AND m.deleted_at IS NULL
  AND p.code = 'settings' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.name <> '文件管理'
       OR m.route_path <> '/settings/files' OR m.sort <> 26)

-- name: NewPluginRepositoryUpdateSysTranslation6
UPDATE sys_translation SET value = 'File Management', updated_at = NOW()
WHERE code = 'menu.system_file' AND lang = 'en' AND value <> 'File Management'

-- name: NewPluginRepositoryUpdateSysMenu14
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/settings/notices', sort = 25, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_notice' AND m.deleted_at IS NULL
  AND p.code = 'settings' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.route_path <> '/settings/notices' OR m.sort <> 25)

-- name: NewPluginRepositoryUpdateSysMenu15
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/translations',
    sort = 76, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_translation' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/translations' OR m.sort <> 76)

-- name: NewPluginRepositoryUpdateSysMenu16
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/config',
    sort = 77, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_config' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/config' OR m.sort <> 77)

-- name: NewPluginRepositoryUpdateSysMenu17
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/menus',
    sort = 74, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_menu' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/menus' OR m.sort <> 74)

-- name: NewPluginRepositoryUpdateSysMenu18
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/dictionaries',
    sort = 75, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_dict' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/dictionaries' OR m.sort <> 75)

-- name: NewPluginRepositoryUpdateSysMenu19
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/users',
    sort = 73, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_user' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/users' OR m.sort <> 73)

-- name: NewPluginRepositoryUpdateSysMenu20
UPDATE sys_menu m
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
       OR m.route_path IS DISTINCT FROM v.route_path OR m.sort IS DISTINCT FROM v.sort)

-- name: NewPluginRepositoryUpdateSysMenu21
UPDATE sys_menu
SET deleted_at = NOW(), updated_at = NOW()
WHERE code = 'organization' AND deleted_at IS NULL

-- name: NewPluginRepositoryDeleteSysRoleMenu7
DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM sys_menu WHERE code = 'organization')

-- name: NewPluginRepositoryDeleteSysPlanMenu
DELETE FROM sys_plan_menu
WHERE menu_id IN (SELECT id FROM sys_menu WHERE code = 'organization')

-- name: NewPluginRepositoryWithSysMenu4
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu
  WHERE code IN ('system_menu', 'system_dict', 'system_translation', 'system_config', 'system_plugin')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM moved)

-- name: NewPluginRepositoryWithSysMenu5
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu
  WHERE code IN ('system_menu', 'system_dict', 'system_translation', 'system_config', 'system_plugin')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM moved)
  AND role_id NOT IN (SELECT id FROM sys_role WHERE code = 'super_admin' AND deleted_at IS NULL)

-- name: NewPluginRepositoryWithSysMenu6
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code IN ('system_job', 'system_job_log')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM moved)

-- name: NewPluginRepositoryWithSysMenu7
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code IN ('system_job', 'system_job_log')
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM moved)
  AND role_id NOT IN (SELECT id FROM sys_role WHERE code = 'super_admin' AND deleted_at IS NULL)

-- name: NewPluginRepositoryWithSysMenu8
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code = 'system_user'
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_plan_menu WHERE menu_id IN (SELECT id FROM moved)

-- name: NewPluginRepositoryWithSysMenu9
WITH RECURSIVE moved AS (
  SELECT id FROM sys_menu WHERE code = 'system_user'
  UNION ALL
  SELECT child.id FROM sys_menu child
  INNER JOIN moved parent ON child.parent_id = parent.id
  WHERE child.deleted_at IS NULL
)
DELETE FROM sys_role_menu
WHERE menu_id IN (SELECT id FROM moved)
  AND role_id NOT IN (SELECT id FROM sys_role WHERE code = 'super_admin' AND deleted_at IS NULL)

-- name: NewPluginRepositoryUpdateSysMenu22
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/operations/online-users', sort = 52, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_online' AND m.deleted_at IS NULL
  AND p.code = 'operations' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.route_path <> '/operations/online-users' OR m.sort <> 52)

-- name: NewPluginRepositoryUpdateSysMenu23
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/operations/login-logs', sort = 53, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_login_log' AND m.deleted_at IS NULL
  AND p.code = 'operations' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.route_path <> '/operations/login-logs' OR m.sort <> 53)

-- name: NewPluginRepositoryUpdateSysMenu24
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/operations/operation-logs', sort = 54, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_operation_log' AND m.deleted_at IS NULL
  AND p.code = 'operations' AND p.deleted_at IS NULL
  AND (m.parent_id <> p.id OR m.route_path <> '/operations/operation-logs' OR m.sort <> 54)

-- name: NewPluginRepositoryUpdateSysMenu25
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/jobs',
    sort = 79, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_job' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/jobs' OR m.sort <> 79)

-- name: NewPluginRepositoryUpdateSysMenu26
UPDATE sys_menu m
SET parent_id = p.id, route_path = '/platform/job-logs',
    sort = 80, updated_at = NOW()
FROM sys_menu p
WHERE m.code = 'system_job_log' AND m.deleted_at IS NULL
  AND p.code = 'platform' AND p.deleted_at IS NULL
  AND (m.parent_id IS DISTINCT FROM p.id
       OR m.route_path IS DISTINCT FROM '/platform/job-logs' OR m.sort <> 80)

-- name: NewPluginRepositoryInsertSysRoleMenu5
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, 1, id FROM sys_menu
WHERE code = 'operations' AND deleted_at IS NULL
ON CONFLICT DO NOTHING

-- name: NewPluginRepositoryDeleteSysRoleMenu8
DELETE FROM sys_role_menu WHERE menu_id IN (
  SELECT id FROM sys_menu WHERE code IN (
    'messages', 'files', 'file_assets', 'tools', 'security', 'ops',
    'my_messages', 'system_file_recycle', 'system_storage',
    'system_token', 'system_error_log', 'system_webhook'
  )
)

-- name: NewPluginRepositoryDeleteSysMenu7
DELETE FROM sys_menu WHERE code IN (
  'messages', 'files', 'file_assets', 'tools', 'security', 'ops',
  'my_messages', 'system_file_recycle', 'system_storage',
  'system_token', 'system_error_log', 'system_webhook'
)

-- name: NewPluginRepositoryDeleteSysTranslation6
DELETE FROM sys_translation WHERE code IN (
  'menu.messages', 'menu.files', 'menu.file_assets', 'menu.tools', 'menu.security', 'menu.ops',
  'menu.my_messages', 'menu.system_file_recycle', 'menu.system_storage',
  'menu.system_token', 'menu.system_error_log', 'menu.system_webhook'
)

-- name: NewPluginRepositoryInsertSysDictType
INSERT INTO sys_dict_type (code, name, display_type, enabled, is_system, remark)
SELECT v.code, v.name, v.display_type, TRUE, TRUE, v.remark
FROM (VALUES
  ('user_sex', '性别', 'segmented', '通用性别选项'),
  ('priority', '优先级', 'segmented', '通用优先级选项'),
  ('mail_source', '邮件来源', 'dropdown', '系统邮件来源选项')
) AS v(code, name, display_type, remark)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_dict_type t
  WHERE t.code = v.code AND t.deleted_at IS NULL
)

-- name: NewPluginRepositoryInsertSysDictItem
INSERT INTO sys_dict_item (dict_type_id, label, value, color, css_class, sort, enabled, is_default, remark)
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
)

-- name: NewPluginRepositoryUpdateSysDictItem2
UPDATE sys_dict_item i SET label = '保密', updated_at = NOW()
FROM sys_dict_type t
WHERE i.dict_type_id = t.id AND t.code = 'user_sex'
  AND i.value = 'unknown' AND i.label = '未知' AND i.deleted_at IS NULL

-- name: NewPluginRepositoryInsertSysTranslation3
INSERT INTO sys_translation (code, lang, value)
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
)

-- name: NewPluginRepositoryUpdateSysTranslation7
UPDATE sys_translation SET value = 'Undisclosed', updated_at = NOW()
WHERE code = 'dict.user_sex.unknown' AND lang = 'en' AND value = 'Unknown'

-- name: NewPluginRepositoryCreateSysPlanMenu
CREATE TABLE IF NOT EXISTS sys_plan_menu (
  plan_id BIGINT NOT NULL,
  menu_id BIGINT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (plan_id, menu_id)
)

-- name: NewPluginRepositoryExecPgConstraint
DO $$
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
$$

-- name: NewPluginRepositoryCreateIdxPlanMenuMenu
CREATE INDEX IF NOT EXISTS idx_plan_menu_menu ON sys_plan_menu (menu_id)

-- name: NewPluginRepositoryInsertSysPlanMenu
INSERT INTO sys_plan_menu (plan_id, menu_id)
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
ON CONFLICT (plan_id, menu_id) DO NOTHING

-- name: NewPluginRepositoryInsertSysPlanEntitlement2
INSERT INTO sys_plan_entitlement (plan_id, entitlement_key, entitlement_value)
SELECT p.id, 'quota.storage_bytes', '10737418240'
FROM sys_plan p
WHERE p.code = 'free'
  AND NOT EXISTS (
    SELECT 1 FROM sys_plan_entitlement e
    WHERE e.plan_id = p.id AND e.entitlement_key = 'quota.storage_bytes'
  )

-- name: NewPluginRepositoryInsertSysTenantQuota
INSERT INTO sys_tenant_quota (tenant_id, quota_key, limit_value, used_value)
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
SET limit_value = EXCLUDED.limit_value, updated_at = NOW()

-- name: NewPluginRepositoryUpdateSysTenantQuota3
UPDATE sys_tenant_quota q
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
  AND f.total > 0

-- name: NewPluginRepositoryUpdateSysTenantQuota4
UPDATE sys_tenant_quota q
SET used_value = m.total, updated_at = NOW()
FROM (
  SELECT tenant_id, COUNT(*) AS total
  FROM sys_tenant_member
  WHERE enabled = TRUE
  GROUP BY tenant_id
) m
WHERE q.quota_key = 'seats'
  AND q.tenant_id = m.tenant_id
  AND q.used_value <> m.total

-- name: NewPluginRepositoryExecPgConstraint2
DO $$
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
$$

-- name: NewPluginRepositoryAlterSysLoginLog
ALTER TABLE sys_login_log ADD COLUMN IF NOT EXISTS tenant_id BIGINT NOT NULL DEFAULT 0

-- name: NewPluginRepositoryUpdateSysLoginLog
UPDATE sys_login_log l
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
  AND l.user_id = m.user_id

-- name: NewPluginRepositoryUpdateSysLoginLog2
UPDATE sys_login_log l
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
  AND u.username = l.username

-- name: NewPluginRepositoryCreateIdxLoginLogTenantCreated2
CREATE INDEX IF NOT EXISTS idx_login_log_tenant_created
  ON sys_login_log (tenant_id, created_at DESC, id DESC)

-- name: NewPluginRepositoryAlterSysLoginLog2
ALTER TABLE sys_login_log ENABLE ROW LEVEL SECURITY

-- name: NewPluginRepositoryAlterSysLoginLog3
ALTER TABLE sys_login_log FORCE ROW LEVEL SECURITY

-- name: NewPluginRepositoryDrop11
DROP POLICY IF EXISTS tenant_isolation ON sys_login_log

-- name: NewPluginRepositoryCreate5
CREATE POLICY tenant_isolation ON sys_login_log
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id())

-- name: NewPluginRepositoryDrop12
DROP TRIGGER IF EXISTS trg_plan_menu_scope ON sys_plan_menu

-- name: NewPluginRepositoryDropAppCheckPlanMenuScope
DROP FUNCTION IF EXISTS app_check_plan_menu_scope()

-- name: NewPluginRepositoryDropAppMenuEffectiveScope
DROP FUNCTION IF EXISTS app_menu_effective_scope(bigint)

-- name: NewPluginRepositoryAlterSysMenu13
ALTER TABLE sys_menu DROP CONSTRAINT IF EXISTS ck_menu_scope

-- name: NewPluginRepositoryAlterSysMenu14
ALTER TABLE sys_menu DROP COLUMN IF EXISTS scope

-- name: NewPluginRepositoryExecPgClass3
DO $$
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
$$

-- name: withRLSBypassSelect
SELECT set_config('app.rls_bypass', 'on', false)

-- name: withRLSBypassSelect2
SELECT set_config('app.rls_bypass', 'off', false)

-- name: warnIfRLSBypassedSelectPgRoles
SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user

-- name: assertSchemaConstraintsSelectPgConstraint
SELECT conname FROM pg_constraint
WHERE connamespace = 'public'::regnamespace AND contype = 'f'

-- name: assertSchemaConstraintsInsertSysMenu
INSERT INTO sys_menu
  (parent_id, type, name, code, method, path, sort, enabled, plugin_id)
SELECT 0, 'button', p.name, p.code, p.method, p.path, 100, TRUE, ''
FROM sys_api_permission p
ON CONFLICT DO NOTHING

-- name: assertSchemaConstraintsInsertSysRoleMenu
INSERT INTO sys_role_menu (tenant_id, role_id, menu_id)
SELECT 1, rp.role_id, m.id
FROM sys_role_api_permission rp
INNER JOIN sys_api_permission p ON p.id = rp.permission_id
INNER JOIN sys_menu m ON m.code = p.code AND m.type = 'button'
ON CONFLICT DO NOTHING

-- name: assertSchemaConstraintsDropSysMenuApiPermission
DROP TABLE IF EXISTS sys_menu_api_permission

-- name: assertSchemaConstraintsDropSysRoleApiPermission
DROP TABLE IF EXISTS sys_role_api_permission

-- name: assertSchemaConstraintsDropSysApiPermission
DROP TABLE IF EXISTS sys_api_permission

-- name: migrateLegacyAPIPermissionsSelect
SELECT to_regclass('public.sys_api_permission') IS NOT NULL

-- name: UninstallPluginDeleteSysPluginMigration
DELETE FROM sys_plugin_migration WHERE plugin_id = $1

-- name: UninstallPluginDeleteSysTranslation
DELETE FROM sys_translation WHERE code IN (
		    SELECT 'menu.' || code FROM sys_menu WHERE plugin_id = $1
		    UNION ALL
		    SELECT 'perm.' || code FROM sys_menu WHERE plugin_id = $1
		  )

-- name: UninstallPluginDeleteSysTranslationHiddenCode
DELETE FROM sys_translation_hidden_code WHERE code IN (
		    SELECT 'menu.' || code FROM sys_menu WHERE plugin_id = $1
		    UNION ALL
		    SELECT 'perm.' || code FROM sys_menu WHERE plugin_id = $1
		  )

-- name: UninstallPluginDeleteSysRoleMenu
DELETE FROM sys_role_menu WHERE menu_id IN (SELECT id FROM sys_menu WHERE plugin_id = $1)

-- name: UninstallPluginDeleteSysMenu
DELETE FROM sys_menu WHERE plugin_id = $1

-- name: UninstallPluginDeleteSysPlugin
DELETE FROM sys_plugin WHERE plugin_id = $1


-- name: NewPluginRepositoryExecBooleanFlags
DO $$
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
END $$

-- name: UninstallPluginDropTable
DROP TABLE IF EXISTS "%s"
