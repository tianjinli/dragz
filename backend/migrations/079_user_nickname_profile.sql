-- Rename display_name → nickname, add birthday/bio, and make username
-- uniqueness case-insensitive (lower(username)), matching email's lower() index.
BEGIN;

ALTER TABLE sys_user RENAME COLUMN display_name TO nickname;

ALTER TABLE sys_user
  ADD COLUMN IF NOT EXISTS birthday DATE NULL,
  ADD COLUMN IF NOT EXISTS bio VARCHAR(500) NOT NULL DEFAULT '';

DROP INDEX IF EXISTS uk_user_username;
CREATE UNIQUE INDEX uk_user_username ON sys_user (lower(username)) WHERE deleted_at IS NULL;

COMMIT;
