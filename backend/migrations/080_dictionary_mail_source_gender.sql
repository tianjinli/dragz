-- Dictionary-driven presentation for mail sources and gender.
--   * user_sex's third item used to read "未知"/"Unknown"; the rest of the UI
--     calls gender 0 "保密"/"Undisclosed". Only the presentation label changes:
--     the value code `unknown` stays so the code→SMALLINT mapping is stable.
--   * mail_source is a new built-in dictionary backing the mail-log source tag,
--     replacing the hardcoded system.mailLog.sources.* i18n keys.
-- Bootstrap DDL applies the same inserts/updates on every start; this migration
-- keeps a freshly restored database in step before the first service start.
BEGIN;

SELECT set_config('app.rls_bypass', 'on', true);

-- 1. Built-in dictionary types (global catalog, no tenant_id).
INSERT INTO sys_dict_type (code, name, display_type, status, is_system, remark)
SELECT v.code, v.name, v.display_type, 1, TRUE, v.remark
FROM (VALUES
  ('mail_source', '邮件来源', 'dropdown', '系统邮件来源选项')
) AS v(code, name, display_type, remark)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_dict_type t
  WHERE t.code = v.code AND t.deleted_at IS NULL
);

-- 2. Items. user_sex keeps `unknown` as value; only the label is corrected.
INSERT INTO sys_dict_item (dict_type_id, label, value, color, css_class, sort, status, is_default, remark)
SELECT t.id, v.label, v.value, v.color, v.css_class, v.sort, 1, v.is_default, ''
FROM (VALUES
  ('user_sex', '男', 'male', 'blue', '', 1, TRUE),
  ('user_sex', '女', 'female', 'pink', '', 2, FALSE),
  ('user_sex', '保密', 'unknown', '', '', 3, FALSE),
  ('mail_source', '邀请邮件', 'invite', 'blue', '', 1, TRUE),
  ('mail_source', '测试邮件', 'test', 'default', '', 2, FALSE),
  ('mail_source', '验证码邮件', 'verify', 'green', '', 3, FALSE)
) AS v(type_code, label, value, color, css_class, sort, is_default)
JOIN sys_dict_type t ON t.code = v.type_code AND t.deleted_at IS NULL
WHERE NOT EXISTS (
  SELECT 1 FROM sys_dict_item i
  WHERE i.dict_type_id = t.id AND i.value = v.value AND i.deleted_at IS NULL
);

-- 3. Fix the pre-existing "未知" label on older databases (code stays `unknown`).
UPDATE sys_dict_item i SET label = '保密', updated_at = NOW()
FROM sys_dict_type t
WHERE i.dict_type_id = t.id AND t.code = 'user_sex'
  AND i.value = 'unknown' AND i.label = '未知' AND i.deleted_at IS NULL;

-- 4. English translations consumed by localizeDictItems (`dict.<code>.<value>`).
INSERT INTO sys_translation (code, lang, value)
SELECT v.code, 'en', v.value
FROM (VALUES
  ('dict.mail_source', 'Mail Source'),
  ('dict.user_sex.unknown', 'Undisclosed'),
  ('dict.mail_source.invite', 'Invitation'),
  ('dict.mail_source.test', 'Test email'),
  ('dict.mail_source.verify', 'Verification code')
) AS v(code, value)
WHERE NOT EXISTS (
  SELECT 1 FROM sys_translation t
  WHERE t.code = v.code AND t.lang = 'en'
);

UPDATE sys_translation SET value = 'Undisclosed', updated_at = NOW()
WHERE code = 'dict.user_sex.unknown' AND lang = 'en' AND value = 'Unknown';

COMMIT;
