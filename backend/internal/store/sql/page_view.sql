-- name: RecordPageViewInsertSysPageView
INSERT INTO sys_page_view (tenant_id, user_id, path, ip, user_agent)
VALUES ($1, $2, $3, $4, $5)

