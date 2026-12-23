-- OAuth hardening: per-account password usability + 企业微信 agent id.
--
-- password_usable: OAuth auto-registered accounts get an unlearnable random
-- bcrypt hash, so they have no password to fall back on and must keep at
-- least one third-party binding. Accounts that ever set a real password
-- (self-service change or admin reset) flip back to TRUE.
-- Existing oauth_* accounts were created by the auto-register path before the
-- column existed; mark them unusable as a best-effort backfill.
--
-- agent_id: 企业微信 (WeCom) self-built apps need the agent id in the
-- authorize URL alongside the corp id; every other provider leaves it empty.
--
-- Idempotent: a crash between applying the file and recording it in
-- schema_migration can replay this file safely.
BEGIN;

ALTER TABLE public.sys_user
    ADD COLUMN IF NOT EXISTS password_usable boolean NOT NULL DEFAULT TRUE;

UPDATE public.sys_user
SET password_usable = FALSE
WHERE password_usable = TRUE
  AND username LIKE 'oauth\_%';

ALTER TABLE public.sys_auth_provider
    ADD COLUMN IF NOT EXISTS agent_id character varying(64) NOT NULL DEFAULT '';

COMMIT;
