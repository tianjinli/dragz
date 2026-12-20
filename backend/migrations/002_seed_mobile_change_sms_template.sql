-- Seed the mobile-change verification-code scene added for self-service
-- mobile updates. Idempotent so a crash between applying the file and
-- recording it in schema_migration can replay safely.
BEGIN;

INSERT INTO public.sys_sms_template
    (code, category, provider_template_id, enabled, created_at, updated_at, updated_by)
VALUES
    ('mobile_change_code', 'security', '', true, now(), now(), 0)
ON CONFLICT (code) DO NOTHING;

COMMIT;
