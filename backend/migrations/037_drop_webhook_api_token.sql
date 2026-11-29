-- Retire webhooks and personal API tokens (2026-11-28).
--
-- The webhook admin page, the token tab on 在线用户, and the /api/open/v1
-- third-party endpoints all depended on these two tables. Sessions and
-- refresh tokens are unaffected.
--
-- Repeated in bootstrapStatements (DROP TABLE IF EXISTS) because migrations
-- only run against an empty volume; existing databases get the drop there.
BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DROP TABLE IF EXISTS sys_webhook;
DROP TABLE IF EXISTS sys_api_token;

DELETE FROM sys_config WHERE config_key = 'feature.apiToken.enabled';
DELETE FROM sys_plan_entitlement WHERE entitlement_key = 'feature.apiToken.enabled';

COMMIT;
