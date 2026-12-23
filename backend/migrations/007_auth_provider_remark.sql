-- Remark shown on the personal center's social binding card when a provider
-- is not bound yet (e.g. "绑定后可使用 GitHub 账号快捷登录").
--
-- Idempotent: a crash between applying the file and recording it in
-- schema_migration can replay this file safely.
BEGIN;

ALTER TABLE public.sys_auth_provider
    ADD COLUMN IF NOT EXISTS remark character varying(500) DEFAULT ''::character varying NOT NULL;

COMMIT;
