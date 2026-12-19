-- Configurable defaults for scheduled tenant purge and invite validity.
BEGIN;

INSERT INTO sys_config (tenant_id, config_group, config_key, name, value_type, config_value, default_value, remark)
VALUES
  (0, 'security', 'system.scheduledPurgeDays', 'config.label.system_scheduledPurgeDays', 'number', '30', '30', 'config.desc.system_scheduledPurgeDays'),
  (0, 'security', 'security.inviteTtlHours', 'config.label.security_inviteTtlHours', 'number', '72', '72', 'config.desc.security_inviteTtlHours')
ON CONFLICT (tenant_id, config_key) DO NOTHING;

COMMIT;
