-- name: LogMailInsertSysMailLog
INSERT INTO sys_mail_log (tenant_id, mail_config_id, source, recipient, subject, content, status, error, sent_at, template_code, template_lang)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)

-- name: ListMailLogsSelectSysMailLog
SELECT COUNT(*) FROM sys_mail_log
WHERE ($1 = '' OR recipient ILIKE $1 OR subject ILIKE $1 OR content ILIKE $1)
  AND ($2 = '' OR status = $2)

-- The LEFT JOIN deliberately ignores deleted_at: a soft-deleted SMTP account
-- still names the row that used it (audit rows must never show an empty
-- config just because an operator cleaned up the account list).
-- name: ListMailLogsSelectSysMailLog2
SELECT l.id, l.tenant_id, l.source, l.recipient, l.subject, l.content, l.status, l.error, l.created_at,
       l.mail_config_id, COALESCE(c.name, '') AS mail_config_name, l.sent_at,
       l.template_code, l.template_lang
FROM sys_mail_log l
LEFT JOIN sys_mail_config c ON c.id = l.mail_config_id
WHERE ($1 = '' OR l.recipient ILIKE $1 OR l.subject ILIKE $1 OR l.content ILIKE $1)
  AND ($2 = '' OR l.status = $2)
ORDER BY l.created_at DESC, l.id DESC
LIMIT $3 OFFSET $4
