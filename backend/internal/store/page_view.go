package store

import (
	"context"
	"fmt"
	"strings"
)

// PageViewInput is one authenticated SPA navigation beacon.
type PageViewInput struct {
	TenantID  uint64
	UserID    uint64
	Path      string
	IP        string
	UserAgent string
}

// RecordPageView appends one page-enter row for workbench PV/UV charts.
// Empty or invalid paths are ignored so a noisy client cannot fill the table.
func (r *AuthRepository) RecordPageView(ctx context.Context, in PageViewInput) error {
	if in.UserID == 0 {
		return nil
	}
	path := truncate(strings.TrimSpace(in.Path), 500)
	if path == "" || !strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
		return nil
	}
	// Public auth surfaces never run inside AdminLayout, but reject them anyway.
	if strings.HasPrefix(path, "/auth/") || path == "/auth" {
		return nil
	}
	_, err := DBTX(ctx, r.db).ExecContext(ctx, `
INSERT INTO sys_page_view (tenant_id, user_id, path, ip, user_agent)
VALUES ($1, $2, $3, $4, $5)`,
		in.TenantID,
		in.UserID,
		path,
		truncate(strings.TrimSpace(in.IP), 64),
		truncate(strings.TrimSpace(in.UserAgent), 1000),
	)
	if err != nil {
		return fmt.Errorf("record page view: %w", err)
	}
	return nil
}
