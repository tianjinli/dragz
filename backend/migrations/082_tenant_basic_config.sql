-- 082: move basic settings to tenant overrides; drop invite baseUrl (2026-12-06).
--
-- Basic site-identity keys become tenant_overridable. Security policy keys
-- (invite TTL, scheduled purge) stay platform-only. Invite links use the
-- tenant domain / slug host, so mail.invite.baseUrl is retired.
--
-- Idempotent: safe to re-run.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

-- Clear overrides that are no longer allowlisted, then drop the retired key.
DELETE FROM sys_tenant_config
WHERE config_key IN (
  'security.inviteTtlHours',
  'system.scheduledPurgeDays',
  'mail.invite.baseUrl'
);

DELETE FROM sys_config WHERE config_key = 'mail.invite.baseUrl';

UPDATE sys_config SET tenant_overridable = FALSE
WHERE config_key IN (
  'security.inviteTtlHours',
  'system.scheduledPurgeDays'
)
  AND tenant_overridable = TRUE;

UPDATE sys_config SET tenant_overridable = TRUE
WHERE config_key IN (
  'system.dateTimeFormat',
  'system.companyName',
  'system.companySiteLink',
  'system.copyright',
  'system.icp',
  'system.icpLink',
  'notice.revokeWindowMinutes'
)
  AND tenant_overridable = FALSE;

COMMIT;
