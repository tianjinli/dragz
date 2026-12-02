-- Selectable login captcha style: slide (slider puzzle), click (click characters)
-- or rotate (rotate the thumbnail). Existing installs keep the slide captcha.
BEGIN;

INSERT INTO sys_config (tenant_id, config_group, config_key, name, value_type, config_value, default_value, remark)
VALUES (0, 'security', 'security.captcha.type', 'config.label.security_captcha_type', 'string', 'slide', 'slide', 'config.desc.security_captcha_type')
ON CONFLICT (tenant_id, config_key) DO NOTHING;

COMMIT;
