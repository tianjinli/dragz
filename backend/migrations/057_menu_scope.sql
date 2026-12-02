-- Menu scope is the single source of truth for "can this page be selected into
-- a plan". 'tenant' means a plan may bind it; 'platform' means it is reserved
-- for the platform console. The default is 'platform' so a newly added menu
-- cannot accidentally become tenant-visible.
ALTER TABLE sys_menu ADD COLUMN IF NOT EXISTS scope VARCHAR(16) NOT NULL DEFAULT 'platform';

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_menu_scope') THEN
    ALTER TABLE sys_menu
      ADD CONSTRAINT ck_menu_scope CHECK (scope IN ('platform', 'tenant'));
  END IF;
END
$$;

-- Backfill from the live catalogue first: a menu already bound to a plan must
-- stay selectable, whatever its code. The legacy code list covers installs
-- where the free-plan seed did not run. Buttons inherit the default 'platform'
-- because they are expanded from their page, never chosen directly.
UPDATE sys_menu
SET scope = 'tenant'
WHERE deleted_at IS NULL
  AND (
    id IN (SELECT menu_id FROM sys_plan_menu)
    OR code = ANY(ARRAY[
      'dashboard', 'system_member', 'system_department', 'system_position',
      'system_role', 'system_config', 'system_notice', 'system_file',
      'system_online', 'system_login_log', 'system_operation_log'
    ])
  );

-- Keep the boundary enforced for every writer, not only the HTTP handler.
CREATE OR REPLACE FUNCTION app_check_plan_menu_scope() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM sys_menu m
    WHERE m.id = NEW.menu_id
      AND m.deleted_at IS NULL
      AND m.type <> 'button'
      AND m.scope = 'tenant'
  ) THEN
    RAISE EXCEPTION 'menu % is not tenant-selectable', NEW.menu_id
      USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS trg_plan_menu_scope ON sys_plan_menu;
CREATE TRIGGER trg_plan_menu_scope
  BEFORE INSERT OR UPDATE ON sys_plan_menu
  FOR EACH ROW EXECUTE FUNCTION app_check_plan_menu_scope();
