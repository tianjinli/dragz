-- Third-party (OAuth) login audit trail.
--
-- OAuth sign-in happens on public routes before a session exists, so the
-- generic operation log cannot tell the whole story (who came from which
-- provider, which external account, whether the bind/auto-register path was
-- taken). This dedicated table records every meaningful OAuth event with a
-- snapshot of the provider name, so deleting or renaming a provider never
-- rewrites history. Mirrors sys_login_log's tenant RLS + append-only shape.
--
-- Idempotent: a crash between applying the file and recording it in
-- schema_migration can replay this file safely.
BEGIN;

CREATE SEQUENCE IF NOT EXISTS public.sys_oauth_audit_log_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;

CREATE TABLE IF NOT EXISTS public.sys_oauth_audit_log (
    id bigint NOT NULL DEFAULT nextval('public.sys_oauth_audit_log_id_seq'),
    tenant_id bigint DEFAULT 0 NOT NULL,
    -- login | bind | unbind | provider_create | provider_update |
    -- provider_delete | provider_status
    event character varying(32) NOT NULL,
    provider_id bigint DEFAULT 0 NOT NULL,
    provider_type character varying(32) DEFAULT ''::character varying NOT NULL,
    -- Snapshot columns: keep the human-readable names in the row so later
    -- edits to the provider/user cannot mutate historical audit entries.
    provider_name character varying(128) DEFAULT ''::character varying NOT NULL,
    user_id bigint DEFAULT 0 NOT NULL,
    username character varying(64) DEFAULT ''::character varying NOT NULL,
    external_user_id character varying(255) DEFAULT ''::character varying NOT NULL,
    success boolean DEFAULT true NOT NULL,
    failure_reason character varying(255) DEFAULT ''::character varying NOT NULL,
    ip character varying(64) DEFAULT ''::character varying NOT NULL,
    user_agent character varying(1000) DEFAULT ''::character varying NOT NULL,
    device_name character varying(128) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    created_by bigint DEFAULT 0 NOT NULL
);

ALTER SEQUENCE public.sys_oauth_audit_log_id_seq OWNED BY public.sys_oauth_audit_log.id;

ALTER TABLE ONLY public.sys_oauth_audit_log FORCE ROW LEVEL SECURITY;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_policies
        WHERE schemaname = 'public'
          AND tablename = 'sys_oauth_audit_log'
          AND policyname = 'tenant_isolation'
    ) THEN
        CREATE POLICY tenant_isolation ON public.sys_oauth_audit_log
            USING (public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()))
            WITH CHECK (public.app_rls_bypass() OR (tenant_id = public.app_current_tenant_id()));
    END IF;
END
$$;

CREATE INDEX IF NOT EXISTS idx_oauth_audit_tenant_created
    ON public.sys_oauth_audit_log USING btree (tenant_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_oauth_audit_event
    ON public.sys_oauth_audit_log USING btree (event, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_oauth_audit_provider
    ON public.sys_oauth_audit_log USING btree (provider_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_oauth_audit_user
    ON public.sys_oauth_audit_log USING btree (user_id, created_at DESC);

COMMIT;
