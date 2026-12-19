-- 088: retire the global feature switches (2026-12-02).
--
-- Formerly 052_drop_feature_flags.sql. The number was shared with
-- 052_captcha_type.sql; the prefix has to be unique. Nothing after the old
-- number reinserts these keys, so deleting them last is the same result.
--
-- Notice, file upload and scheduler are always on now. The gates were removed
-- from the route table, the jobs runtime and the WebSocket handshake, so the
-- sys_config rows and the matching plan entitlements are dead data. Keep the
-- delete idempotent so a re-run (or an existing database) is harmless.
--
-- Quota.* entitlements are untouched: they are a different mechanism.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DELETE FROM sys_config
 WHERE config_key IN (
   'feature.notice.enabled',
   'feature.fileUpload.enabled',
   'feature.scheduler.enabled'
 );

DELETE FROM sys_plan_entitlement
 WHERE entitlement_key IN (
   'feature.notice.enabled',
   'feature.fileUpload.enabled',
   'feature.scheduler.enabled'
 );

COMMIT;
