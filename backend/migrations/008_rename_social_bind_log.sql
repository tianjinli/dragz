-- Rename sys_oauth_audit_log to sys_social_bind_log: the table now records
-- only binding events (login / bind / unbind). The provider-config event
-- writes were removed from settings.go — every provider create/update/delete/
-- status route lands in sys_operation_log through the generic audit
-- middleware, so the duplicated rows never had a reader (the bind-log page
-- filters event IN ('login','bind','unbind')).
--
-- RLS policy tenant_isolation is attached to the table and follows the
-- rename automatically; only the indexes carry their own names.
--
-- Idempotent: a crash between applying the file and recording it in
-- schema_migration can replay this file safely.
BEGIN;

ALTER TABLE IF EXISTS public.sys_oauth_audit_log
    RENAME TO sys_social_bind_log;

ALTER SEQUENCE IF EXISTS public.sys_oauth_audit_log_id_seq
    RENAME TO sys_social_bind_log_id_seq;

ALTER INDEX IF EXISTS public.idx_oauth_audit_tenant_created
    RENAME TO idx_social_bind_log_tenant_created;
ALTER INDEX IF EXISTS public.idx_oauth_audit_event
    RENAME TO idx_social_bind_log_event;
ALTER INDEX IF EXISTS public.idx_oauth_audit_provider
    RENAME TO idx_social_bind_log_provider;
ALTER INDEX IF EXISTS public.idx_oauth_audit_user
    RENAME TO idx_social_bind_log_user;

COMMIT;
