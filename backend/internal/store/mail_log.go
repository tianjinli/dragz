package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Mail delivery outcomes. Kept in sync with sys_mail_log.status and the
// frontend status tag.
const (
	MailStatusSent    = "sent"
	MailStatusFailed  = "failed"
	MailStatusSkipped = "skipped"
)

// Mail sources distinguish invitation mail from the settings-page test send.
const (
	MailSourceInvite = "invite"
	MailSourceTest   = "test"
	MailSourceVerify = "verify"
)

// MailLog is one row of the outbound mail audit trail.
type MailLog struct {
	ID        uint64    `json:"id"`
	TenantID  uint64    `json:"tenantId"`
	Source    string    `json:"source"`
	Recipient string    `json:"recipient"`
	Subject   string    `json:"subject"`
	Content   string    `json:"content"`
	Status    string    `json:"status"`
	Error     string    `json:"error"`
	CreatedAt time.Time `json:"createdAt"`
}

// MailLogInput is written after every send attempt. TenantID 0 means a
// platform-global message (the settings-page test mail).
type MailLogInput struct {
	TenantID  uint64
	Source    string
	Recipient string
	Subject   string
	Content   string
	Status    string
	Error     string
}

// MailLogFilter is the list page query.
type MailLogFilter struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
	// AllTenants is the super-admin platform view. It reads through the
	// BYPASSRLS handle so test mail (tenant 0) and every tenant's invitation
	// mail appear together; tenant requests leave it false.
	AllTenants bool
}

// LogMail appends one delivery attempt. It uses the platform identity so a
// background invite send can write the row after its tenant transaction has
// already ended; the explicit tenant_id still records the owner.
func (r *TenantRepository) LogMail(ctx context.Context, in MailLogInput) error {
	source := truncate(strings.TrimSpace(in.Source), 32)
	recipient := truncate(strings.TrimSpace(in.Recipient), 255)
	subject := truncate(strings.TrimSpace(in.Subject), 255)
	content := truncate(strings.TrimSpace(in.Content), 2000)
	status := strings.TrimSpace(in.Status)
	if status == "" {
		return fmt.Errorf("mail log requires an explicit status")
	}
	message := truncate(strings.TrimSpace(in.Error), 1000)

	return r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO sys_mail_log (tenant_id, source, recipient, subject, content, status, error)
VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			in.TenantID, source, recipient, subject, content, status, message,
		)
		return err
	})
}

// ListMailLogs returns one page of delivery attempts. RLS scopes a tenant
// request to its own rows; a platform request (bypass) sees everything.
func (r *TenantRepository) ListMailLogs(ctx context.Context, filter MailLogFilter) ([]MailLog, int64, error) {
	page, pageSize := normalizePage(filter.Page, filter.PageSize)
	keyword := strings.TrimSpace(filter.Keyword)
	pattern := ""
	if keyword != "" {
		pattern = "%" + keyword + "%"
	}
	status := strings.TrimSpace(filter.Status)

	db := r.db
	if filter.AllTenants {
		if platformDB := r.platformHandle(); platformDB != nil {
			db = platformDB
		}
	}

	var total int64
	if err := db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM sys_mail_log
WHERE ($1 = '' OR recipient ILIKE $1 OR subject ILIKE $1 OR content ILIKE $1)
  AND ($2 = '' OR status = $2)`, pattern, status).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count mail logs: %w", err)
	}

	rows, err := db.QueryContext(ctx, `
SELECT id, tenant_id, source, recipient, subject, content, status, error, created_at
FROM sys_mail_log
WHERE ($1 = '' OR recipient ILIKE $1 OR subject ILIKE $1 OR content ILIKE $1)
  AND ($2 = '' OR status = $2)
ORDER BY created_at DESC, id DESC
LIMIT $3 OFFSET $4`,
		pattern, status, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("list mail logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]MailLog, 0, pageSize)
	for rows.Next() {
		var item MailLog
		if err := rows.Scan(
			&item.ID, &item.TenantID, &item.Source, &item.Recipient,
			&item.Subject, &item.Content, &item.Status, &item.Error, &item.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan mail log: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate mail logs: %w", err)
	}
	return items, total, nil
}

func truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
