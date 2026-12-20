-- SMS template queries. Platform-global tables without RLS, read and written
-- through AuthRepository on the platform handle. Mirrors mail_template.sql.
-- name: ListSmsTemplatesSelectSysSmsTemplate
SELECT id, code, category, provider_template_id, enabled, created_at, updated_at, updated_by
FROM sys_sms_template
ORDER BY id ASC

-- name: SmsTemplateByCodeSelectSysSmsTemplate
SELECT id, code, category, provider_template_id, enabled, created_at, updated_at, updated_by
FROM sys_sms_template
WHERE code = $1

-- name: SmsTemplateContentsByCodeSelectSysSmsTemplateContent
SELECT c.lang, c.content, c.updated_at, c.updated_by
FROM sys_sms_template_content c
JOIN sys_sms_template t ON t.id = c.template_id
WHERE t.code = $1
ORDER BY c.lang ASC

-- name: SmsTemplateContentRowsSelectSysSmsTemplateContent
SELECT t.code, c.lang, c.content, c.updated_at, c.updated_by
FROM sys_sms_template_content c
JOIN sys_sms_template t ON t.id = c.template_id
ORDER BY t.id ASC, c.lang ASC

-- name: UpsertSmsTemplateContentInsertSysSmsTemplateContent
INSERT INTO sys_sms_template_content
  (template_id, lang, content, updated_at, updated_by)
SELECT id, $2, $3, NOW(), $4
FROM sys_sms_template
WHERE code = $1
ON CONFLICT (template_id, lang) DO UPDATE
SET content = EXCLUDED.content,
    updated_at = NOW(),
    updated_by = EXCLUDED.updated_by

-- name: TouchSmsTemplateUpdateSysSmsTemplate
UPDATE sys_sms_template
SET updated_at = NOW(), updated_by = $2
WHERE code = $1

-- name: SetSmsTemplateEnabledUpdateSysSmsTemplate
UPDATE sys_sms_template
SET enabled = $2, updated_at = NOW(), updated_by = $3
WHERE code = $1

-- name: SetSmsTemplateProviderIDUpdateSysSmsTemplate
UPDATE sys_sms_template
SET provider_template_id = $2, updated_at = NOW(), updated_by = $3
WHERE code = $1

-- name: ResetSmsTemplateDeleteSysSmsTemplateContent
DELETE FROM sys_sms_template_content
WHERE template_id = (SELECT id FROM sys_sms_template WHERE code = $1)

-- name: DeleteSmsTemplateContentByLangDeleteSysSmsTemplateContent
DELETE FROM sys_sms_template_content
WHERE template_id = (SELECT id FROM sys_sms_template WHERE code = $1) AND lang = $2
