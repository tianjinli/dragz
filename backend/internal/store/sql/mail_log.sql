-- name: LogMailInsertSysMailLog
INSERT INTO sys_mail_log (tenant_id, source, recipient, subject, content, status, error)
VALUES ($1, $2, $3, $4, $5, $6, $7)

-- name: ListMailLogsSelectSysMailLog
SELECT COUNT(*) FROM sys_mail_log
WHERE ($1 = '' OR recipient ILIKE $1 OR subject ILIKE $1 OR content ILIKE $1)
  AND ($2 = '' OR status = $2)

-- name: ListMailLogsSelectSysMailLog2
SELECT id, tenant_id, source, recipient, subject, content, status, error, created_at
FROM sys_mail_log
WHERE ($1 = '' OR recipient ILIKE $1 OR subject ILIKE $1 OR content ILIKE $1)
  AND ($2 = '' OR status = $2)
ORDER BY created_at DESC, id DESC
LIMIT $3 OFFSET $4

