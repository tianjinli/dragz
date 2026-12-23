-- IP 归属地 on the social-user audit trail (mirrors sys_login_log.location).
-- Stores an ipgeo message id for non-routable ranges, or '' for public IPs
-- awaiting a GeoIP lookup; the HTTP layer localizes it before returning rows.
--
-- Idempotent: a crash between applying the file and recording it in
-- schema_migration can replay this file safely.
BEGIN;

ALTER TABLE public.sys_oauth_audit_log
    ADD COLUMN IF NOT EXISTS location character varying(255) DEFAULT ''::character varying NOT NULL;

COMMIT;
