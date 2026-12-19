-- Retire the external notification channel plugin (2026-11-27).
--
-- Drops the plugin's three tables plus the per-user channel preference table.
-- The preference never had an admin UI surface, no query gated delivery on it
-- (IsNotifyChannelEnabled was generated but never called), and the frontend
-- API wrappers were unreferenced. Delivery is unconditional since the
-- product decision recorded in store/notification.go.
--
-- Repeated in bootstrapStatements (DROP TABLE IF EXISTS) because migrations
-- only run against an empty volume; existing databases get the drop there.
BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

DROP TABLE IF EXISTS notify_log;
DROP TABLE IF EXISTS notify_template;
DROP TABLE IF EXISTS notify_channel;
DROP TABLE IF EXISTS sys_user_notify_pref;

COMMIT;
