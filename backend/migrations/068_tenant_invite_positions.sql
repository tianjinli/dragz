-- Invites can carry position assignments applied when the invite is accepted.
BEGIN;

ALTER TABLE sys_tenant_invite
  ADD COLUMN IF NOT EXISTS position_ids BIGINT[] NOT NULL DEFAULT '{}'::bigint[];

COMMIT;
