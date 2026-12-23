-- Hand the legacy core menu row over to this plugin.
--
-- The core baseline migration (migrations/001_system_init.sql) is immutable and
-- still seeds the 通知公告 page with plugin_id = ''. The plugin menu sync refuses
-- to take over a row owned by another owner, so the ownership transfer has to
-- happen here, before the sync runs on enable. The row id and every grant in
-- sys_role_menu / sys_plan_menu stay untouched; only the owner changes.
--
-- On a fresh install the row is created by the baseline migration first, so
-- this UPDATE always finds it. After an uninstall the row is gone and the sync
-- inserts a new one from Meta.Menus; this statement is then a no-op.
UPDATE sys_menu
SET plugin_id = 'notice', updated_at = NOW()
WHERE code = 'system_notice' AND plugin_id = '' AND deleted_at IS NULL;
