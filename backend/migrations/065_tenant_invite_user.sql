-- Bind an invite to an existing account when the operator picks a user.
-- Empty/null means the invite link stays open (email match still applies).
BEGIN;

ALTER TABLE sys_tenant_invite ADD COLUMN IF NOT EXISTS invited_user_id BIGINT NULL;

CREATE INDEX IF NOT EXISTS idx_tenant_invite_pending_user
  ON sys_tenant_invite (tenant_id, invited_user_id)
  WHERE status = 'pending' AND invited_user_id IS NOT NULL;

COMMIT;
