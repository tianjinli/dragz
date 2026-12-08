-- 092: status semantics hardening (2026-12-08).
--
-- Three separate problems, all about the `status` family of columns:
--
-- 1. Menu visibility drift. Migration 060 mirrored `status = 0` into
--    `visible = FALSE`, so a menu disabled at that time and re-enabled later
--    stays out of the sidebar (queries require both flags) until an operator
--    also flips the separate "visible" switch. Repair every row once, including
--    rows that are still disabled today: otherwise enabling one of those later
--    hits the same trap. The job log page is the only core page that is
--    intentionally hidden from the sidebar while remaining routable, so it is
--    the single exclusion.
--
-- 2. Lifecycle vocabularies were only enforced by Go/SQL literals. Unlike the
--    0/1 flags (022) and subscriptions (055), files, notices, invitations and
--    mail logs had no CHECK, so a typo or a future code path could write an
--    unknown state and the UI would fall back to the raw string.
--
-- 3. sys_mail_log.status defaulted to 'sent'. Any caller that forgot to pass
--    an outcome was silently recorded as a successful delivery, which defeats
--    the purpose of the audit trail. The outcome must be explicit.

BEGIN;

-- ---- 1. menu visibility repair -------------------------------------------
UPDATE sys_menu
SET visible = TRUE,
    updated_at = NOW()
WHERE deleted_at IS NULL
  AND visible = FALSE
  AND code <> 'system_job_log';

-- ---- 2. lifecycle status vocabularies ------------------------------------
-- NOT VALID keeps the deploy safe when a legacy row still carries an old
-- value: existing rows are left untouched while every new write is checked.
-- After auditing the data, run VALIDATE CONSTRAINT separately.
ALTER TABLE sys_file DROP CONSTRAINT IF EXISTS ck_sys_file_status;
ALTER TABLE sys_file ADD CONSTRAINT ck_sys_file_status
  CHECK (status IN ('pending', 'ready', 'failed', 'recycled', 'purged')) NOT VALID;

ALTER TABLE sys_notice DROP CONSTRAINT IF EXISTS ck_sys_notice_status;
ALTER TABLE sys_notice ADD CONSTRAINT ck_sys_notice_status
  CHECK (status IN ('draft', 'published', 'revoked')) NOT VALID;

ALTER TABLE sys_tenant_invite DROP CONSTRAINT IF EXISTS ck_sys_tenant_invite_status;
ALTER TABLE sys_tenant_invite ADD CONSTRAINT ck_sys_tenant_invite_status
  CHECK (status IN ('pending', 'accepted', 'revoked', 'expired')) NOT VALID;

ALTER TABLE sys_mail_log DROP CONSTRAINT IF EXISTS ck_sys_mail_log_status;
ALTER TABLE sys_mail_log ADD CONSTRAINT ck_sys_mail_log_status
  CHECK (status IN ('sent', 'failed', 'skipped')) NOT VALID;

ALTER TABLE sys_tenant DROP CONSTRAINT IF EXISTS ck_sys_tenant_purge_status;
ALTER TABLE sys_tenant ADD CONSTRAINT ck_sys_tenant_purge_status
  CHECK (purge_status IN ('', 'pending_delete', 'purged')) NOT VALID;

-- ---- 3. mail outcome must be explicit ------------------------------------
ALTER TABLE sys_mail_log ALTER COLUMN status DROP DEFAULT;

COMMENT ON COLUMN sys_mail_log.status IS
  'Delivery outcome: sent | failed | skipped. No default: the caller must state the result.';

-- ---- 4. document intentional deviations from "0 = disabled" --------------
COMMENT ON COLUMN sys_scheduled_job.status IS
  '0 = disabled (not scheduled), 1 = enabled. Manual runs stay available while disabled.';
COMMENT ON COLUMN sys_auth_provider.status IS
  '0 = disabled, 1 = enabled. Providers start disabled until an operator enables them.';
COMMENT ON COLUMN sys_outbox.status IS
  'Delivery lifecycle: 0 pending, 1 sent, 2 dead, 3 processing. Not an enabled/disabled flag.';
COMMENT ON COLUMN sys_menu.visible IS
  'Sidebar visibility. FALSE keeps the node routable and its buttons granted; status=0 hides it as well.';

COMMIT;
