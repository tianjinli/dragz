-- 095: entity-backed mail configuration (2026-12-16).
--
-- SMTP settings used to live as mail.smtp.* rows in sys_config. That made it
-- impossible to keep multiple accounts, test one before promoting it, or
-- enable/disable a sender without deleting keys. sys_mail_config mirrors the
-- storage-config entity instead: one row per SMTP account, exactly one default,
-- each row testable in isolation.
--
-- The old config values are copied verbatim: the password is already sealed by
-- security.SecretBox, and the new reader decrypts it with the same master key.
-- After the copy the mail.smtp.* catalogue rows are removed so there is only
-- one source of truth. Idempotent: the table, index and seed row are guarded.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

CREATE TABLE IF NOT EXISTS sys_mail_config (
  id BIGSERIAL,
  name VARCHAR(128) NOT NULL,
  smtp_host VARCHAR(255) NOT NULL DEFAULT '',
  smtp_port INT NOT NULL DEFAULT 465,
  encryption VARCHAR(16) NOT NULL DEFAULT 'tls',
  username VARCHAR(255) NOT NULL DEFAULT '',
  password_encrypted TEXT NOT NULL DEFAULT '',
  test_to VARCHAR(255) NOT NULL DEFAULT '',
  is_default BOOLEAN NOT NULL DEFAULT FALSE,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_by BIGINT NOT NULL DEFAULT 0,
  deleted_at TIMESTAMPTZ NULL,
  PRIMARY KEY (id),
  CONSTRAINT ck_mail_config_encryption CHECK (encryption IN ('tls', 'starttls')),
  CONSTRAINT ck_mail_config_default_enabled CHECK (NOT is_default OR enabled)
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_mail_config_default
  ON sys_mail_config ((is_default)) WHERE is_default AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_mail_config_deleted ON sys_mail_config (deleted_at);

-- One migrated row on every database, including a fresh install where all
-- mail.smtp.* keys are absent. An empty host keeps mail deliberately
-- unconfigured: ConfigMailer returns ErrUnconfigured and invites are skipped.
INSERT INTO sys_mail_config
  (name, smtp_host, smtp_port, encryption, username, password_encrypted,
   test_to, is_default, enabled)
SELECT '本地邮件',
       COALESCE((SELECT config_value FROM sys_config WHERE config_key = 'mail.smtp.host'), ''),
       CASE
         WHEN COALESCE((SELECT config_value FROM sys_config WHERE config_key = 'mail.smtp.port'), '') ~ '^[0-9]+$'
              AND (SELECT config_value FROM sys_config WHERE config_key = 'mail.smtp.port')::int BETWEEN 1 AND 65535
           THEN (SELECT config_value FROM sys_config WHERE config_key = 'mail.smtp.port')::int
         ELSE 465
       END,
       CASE (SELECT config_value FROM sys_config WHERE config_key = 'mail.smtp.encryption')::text
         WHEN 'starttls' THEN 'starttls'
         ELSE 'tls'
       END,
       COALESCE((SELECT config_value FROM sys_config WHERE config_key = 'mail.smtp.username'), ''),
       COALESCE((SELECT config_value FROM sys_config WHERE config_key = 'mail.smtp.password'), ''),
       COALESCE((SELECT config_value FROM sys_config WHERE config_key = 'mail.smtp.testTo'), ''),
       TRUE, TRUE
WHERE NOT EXISTS (SELECT 1 FROM sys_mail_config);

-- The entity is the only writable mail setting from now on.
DELETE FROM sys_config WHERE config_key LIKE 'mail.smtp.%';

COMMIT;
