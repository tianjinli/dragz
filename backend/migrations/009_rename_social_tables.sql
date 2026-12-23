-- Rename the social tables into the sys_social_* family so providers, bound
-- accounts and the event trail share one prefix:
--   sys_auth_provider -> sys_social_provider
--   sys_user_identity -> sys_social_user
-- alongside the existing sys_social_bind_log.
--
-- The touch trigger and any RLS policy follow the table rename automatically;
-- sequences, indexes and constraints carry their own names and are renamed
-- explicitly. Renaming a constraint-backed index also renames its constraint.
--
-- Idempotent: a crash between applying the file and recording it in
-- schema_migration can replay this file safely.
BEGIN;

ALTER TABLE IF EXISTS public.sys_auth_provider
    RENAME TO sys_social_provider;
ALTER TABLE IF EXISTS public.sys_user_identity
    RENAME TO sys_social_user;

ALTER SEQUENCE IF EXISTS public.sys_auth_provider_id_seq
    RENAME TO sys_social_provider_id_seq;
ALTER SEQUENCE IF EXISTS public.sys_user_identity_id_seq
    RENAME TO sys_social_user_id_seq;

ALTER INDEX IF EXISTS public.idx_auth_provider_type
    RENAME TO idx_social_provider_type;

ALTER INDEX IF EXISTS public.sys_auth_provider_pkey
    RENAME TO sys_social_provider_pkey;
ALTER INDEX IF EXISTS public.sys_user_identity_pkey
    RENAME TO sys_social_user_pkey;
ALTER INDEX IF EXISTS public.uk_user_identity_external
    RENAME TO uk_social_user_external;
ALTER INDEX IF EXISTS public.uk_user_identity_user
    RENAME TO uk_social_user_user;

COMMIT;
