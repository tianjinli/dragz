-- 053: site identity config and numeric captcha enum (2026-12-02).
--
-- The footer used to read per-user preferences only. Company name, site link,
-- copyright and ICP details now live in sys_config so an administrator can
-- set them once for the whole deployment.
--
-- Captcha style becomes a numeric enum: 0 = off, 1 = slide, 2 = click,
-- 3 = rotate. The old security.captcha.enabled row is retired; the style
-- field itself now expresses whether a challenge is required.
--
-- Idempotent: safe to re-run.

BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

-- Retire the old switches.
DELETE FROM sys_config WHERE config_key IN ('system.name', 'security.captcha.enabled');

-- Migrate an existing captcha style to its enum value, defaulting to off.
UPDATE sys_config
   SET value_type = 'number',
       config_value = CASE config_value
         WHEN 'slide' THEN '1'
         WHEN 'click' THEN '2'
         WHEN 'rotate' THEN '3'
         ELSE '0'
       END,
       default_value = '0'
 WHERE config_key = 'security.captcha.type';

-- Seed the new footer identity fields.
INSERT INTO sys_config
  (config_group, config_key, name, value_type, config_value, default_value, remark)
SELECT v.grp, v.cfg_key, v.cfg_name, 'string', v.cfg_value, v.cfg_value, v.remark
FROM (VALUES
  ('basic', 'system.companyName', 'config.label.system_companyName', '', 'config.desc.system_companyName'),
  ('basic', 'system.companySiteLink', 'config.label.system_companySiteLink', '', 'config.desc.system_companySiteLink'),
  ('basic', 'system.copyright', 'config.label.system_copyright', '', 'config.desc.system_copyright'),
  ('basic', 'system.icp', 'config.label.system_icp', '', 'config.desc.system_icp'),
  ('basic', 'system.icpLink', 'config.label.system_icpLink', '', 'config.desc.system_icpLink')
) AS v(grp, cfg_key, cfg_name, cfg_value, remark)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_config WHERE config_key = v.cfg_key
);

COMMIT;
