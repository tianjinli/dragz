-- Core paths must survive a plugin that drops its own inbox tables.
--
-- sys_notice / sys_notice_read / sys_notification are created in the core
-- baseline because the invite, member-removal and dashboard paths used them
-- before notice became a plugin. Core must not hard-depend on their existence:
-- if a future notice plugin declares DropTables for them, core reads and
-- writes degrade to no-ops instead of failing the whole transaction.
--
-- All functions are SECURITY INVOKER (default) with a pinned search_path, so
-- dynamic SQL inside them still obeys the caller's FORCE RLS policies and
-- app_rls_bypass() setting. Idempotent: safe to replay after a crash between
-- execution and recording the version in schema_migration.
BEGIN;

CREATE OR REPLACE FUNCTION public.dragz_count_unread_notices(p_user_id bigint)
RETURNS bigint
LANGUAGE plpgsql
STABLE
SET search_path = public, pg_temp
AS $fn$
DECLARE
  v_count bigint := 0;
BEGIN
  IF to_regclass('public.sys_notice') IS NULL
     OR to_regclass('public.sys_notice_read') IS NULL THEN
    RETURN 0;
  END IF;
  EXECUTE $q$
    SELECT COUNT(*) FROM sys_notice n
    WHERE n.deleted_at IS NULL AND n.status = 'published'
      AND (n.publish_at IS NULL OR n.publish_at <= NOW())
      AND NOT EXISTS (
        SELECT 1 FROM sys_notice_read nr
        WHERE nr.notice_id = n.id AND nr.user_id = $1)
  $q$ INTO v_count USING p_user_id;
  RETURN v_count;
END;
$fn$;

CREATE OR REPLACE FUNCTION public.dragz_count_unread_notifications(p_user_id bigint)
RETURNS bigint
LANGUAGE plpgsql
STABLE
SET search_path = public, pg_temp
AS $fn$
DECLARE
  v_count bigint := 0;
BEGIN
  IF to_regclass('public.sys_notification') IS NULL THEN
    RETURN 0;
  END IF;
  EXECUTE $q$
    SELECT COUNT(*) FROM sys_notification nt
    WHERE nt.user_id = $1 AND nt.read_at IS NULL
  $q$ INTO v_count USING p_user_id;
  RETURN v_count;
END;
$fn$;

CREATE OR REPLACE FUNCTION public.dragz_delete_tenant_inbox(
  p_tenant_id bigint, p_user_id bigint)
RETURNS void
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $fn$
BEGIN
  IF to_regclass('public.sys_notification') IS NOT NULL THEN
    EXECUTE $q$
      DELETE FROM sys_notification WHERE tenant_id = $1 AND user_id = $2
    $q$ USING p_tenant_id, p_user_id;
  END IF;
  IF to_regclass('public.sys_notice_read') IS NOT NULL THEN
    EXECUTE $q$
      DELETE FROM sys_notice_read WHERE tenant_id = $1 AND user_id = $2
    $q$ USING p_tenant_id, p_user_id;
  END IF;
END;
$fn$;

CREATE OR REPLACE FUNCTION public.dragz_notify_invite_user(
  p_tenant_id bigint, p_user_id bigint,
  p_title text, p_content text, p_biz_id text)
RETURNS void
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $fn$
BEGIN
  IF to_regclass('public.sys_notification') IS NULL THEN
    RETURN;
  END IF;
  IF EXISTS (
    SELECT 1 FROM sys_notification
    WHERE user_id = p_user_id AND biz_type = 'tenant_invite' AND biz_id = p_biz_id
  ) THEN
    RETURN;
  END IF;
  INSERT INTO sys_notification (tenant_id, user_id, channel, title, content, biz_type, biz_id)
  VALUES (p_tenant_id, p_user_id, 'invite', p_title, p_content, 'tenant_invite', p_biz_id);
END;
$fn$;

COMMIT;
