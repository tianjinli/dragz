-- Social config cleanup: remove provider icon and manual-binding-only leftovers.
--
-- The admin page no longer exposes a provider icon, binding rule, auto
-- register or default role: every provider is bound manually from the
-- personal center, and unbound external identities always go through the
-- bind-with-existing-account flow. issuer_url was already unused after the
-- OIDC/Microsoft provider types were removed.
--
-- Idempotent: a crash between applying the file and recording it in
-- schema_migration can replay this file safely.
BEGIN;

ALTER TABLE public.sys_auth_provider
    DROP COLUMN IF EXISTS icon,
    DROP COLUMN IF EXISTS issuer_url,
    DROP COLUMN IF EXISTS auto_register,
    DROP COLUMN IF EXISTS default_role_id,
    DROP COLUMN IF EXISTS binding_rule;

COMMIT;
