-- 093: Normalise enable/disable and 0/1 flags to BOOLEAN; string outbox lifecycle.
--
-- Generic `status SMALLINT` on catalog rows meant every query had to remember
-- `= 1` vs enabled semantics, while other tables used VARCHAR lifecycle
-- `status`. This migration renames the former to `enabled BOOLEAN` and converts
-- the remaining SMALLINT flags. sys_outbox keeps `status` as VARCHAR delivery
-- state (pending | sent | dead | processing).
--
-- Idempotent: skips columns already BOOLEAN or VARCHAR; safe to repeat.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DROP INDEX IF EXISTS idx_storage_default;
-- idx_outbox_claimed is a partial index whose predicate is `status = 3`; it
-- cannot survive the smallint -> VARCHAR rewrite below. Recreated at the end.
DROP INDEX IF EXISTS idx_outbox_claimed;

-- ---- enable/disable: status SMALLINT → enabled BOOLEAN --------------------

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
      -- status is gone after the rename; the merge branch below must not fire.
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
END $$;

-- ---- named SMALLINT flags → BOOLEAN ---------------------------------------

-- Both constraint names exist depending on whether 084_rename_job_log ran.
-- They must go before the type change: a CHECK like `success = ANY(ARRAY[0,1])`
-- is re-parsed against the new BOOLEAN type and fails with `boolean = integer`.
ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS ck_sys_scheduled_job_log_success;
ALTER TABLE sys_scheduled_job_log DROP CONSTRAINT IF EXISTS ck_sys_job_log_success;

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
END $$;

-- ---- sys_outbox lifecycle VARCHAR -----------------------------------------
DO $$
DECLARE
  current_type TEXT;
BEGIN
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
END $$;

ALTER TABLE sys_outbox DROP CONSTRAINT IF EXISTS ck_sys_outbox_status;
ALTER TABLE sys_outbox ADD CONSTRAINT ck_sys_outbox_status
  CHECK (status IN ('pending', 'sent', 'dead', 'processing'));

CREATE INDEX IF NOT EXISTS idx_storage_default ON sys_storage_config (is_default, enabled);
CREATE INDEX IF NOT EXISTS idx_outbox_claimed ON sys_outbox (claimed_at)
  WHERE status = 'processing';

COMMENT ON COLUMN sys_scheduled_job.enabled IS
  'FALSE = disabled (not scheduled), TRUE = enabled. Manual runs stay available while disabled.';
COMMENT ON COLUMN sys_auth_provider.enabled IS
  'FALSE = disabled, TRUE = enabled. Providers start disabled until an operator enables them.';
COMMENT ON COLUMN sys_outbox.status IS
  'Delivery lifecycle: pending | sent | dead | processing. Not an enabled/disabled flag.';
COMMENT ON COLUMN sys_menu.visible IS
  'Sidebar visibility. FALSE keeps the node routable and its buttons granted; enabled=FALSE hides it as well.';

COMMIT;