-- Enforce at the schema level the contract the notice API already guarantees:
-- a targeted notification can never address the whole tenant; announcements
-- are the only broadcast kind. One-sided on purpose: "announcement with a
-- scope" is unreachable through the API, and retyping such legacy rows would
-- change their audience, so the constraint does not police that direction.
BEGIN;

-- Normalize legacy rows written before the API validated the pair. A
-- notification addressed to everyone is by definition an announcement, so
-- retyping keeps the audience identical.
UPDATE sys_notice
SET notice_type = 'announcement'
WHERE notice_type = 'notification' AND target_type = 'all';

ALTER TABLE sys_notice
  ADD CONSTRAINT ck_sys_notice_target
  CHECK (notice_type <> 'notification' OR target_type <> 'all');

COMMIT;
