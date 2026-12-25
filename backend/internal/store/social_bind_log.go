package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"dragz-admin/backend/internal/pkg/ipgeo"
)

// Social binding events written to sys_social_bind_log. Sign-in events live in
// sys_login_log; kept in sync with the event column and the handler call sites.
const (
	SocialBindLogBind   = "bind"
	SocialBindLogUnbind = "unbind"
)

// SocialBindLog is one row of the social binding event trail.
type SocialBindLog struct {
	ID             uint64    `json:"id"`
	TenantID       uint64    `json:"tenantId"`
	Event          string    `json:"event"`
	ProviderID     uint64    `json:"providerId"`
	ProviderType   string    `json:"providerType"`
	ProviderName   string    `json:"providerName"`
	UserID         uint64    `json:"userId"`
	Username       string    `json:"username"`
	ExternalUserID string    `json:"externalUserId"`
	Success        bool      `json:"success"`
	FailureReason  string    `json:"failureReason"`
	IP             string    `json:"ip"`
	Location       string    `json:"location"`
	UserAgent      string    `json:"userAgent"`
	DeviceName     string    `json:"deviceName"`
	CreatedAt      time.Time `json:"createdAt"`
	CreatedBy      uint64    `json:"createdBy"`
}

// SocialBindLogInput is written after every meaningful binding event. TenantID
// 0 means a platform-level event. Snapshot fields are normalized here so
// callers do not need to know the column widths.
type SocialBindLogInput struct {
	TenantID       uint64
	Event          string
	ProviderID     uint64
	ProviderType   string
	ProviderName   string
	UserID         uint64
	Username       string
	ExternalUserID string
	Success        bool
	FailureReason  string
	IP             string
	UserAgent      string
	DeviceName     string
	CreatedBy      uint64
}

// SocialBindLogFilter is the list-page query. Keyword matches the local
// username or the external social account id.
type SocialBindLogFilter struct {
	Event        string
	ProviderType string
	Success      string // "" | "true" | "false"
	Keyword      string
	Page         int
	PageSize     int
	// AllTenants is the super-admin platform view: a bypass transaction sees
	// every tenant's rows plus the tenant-0 platform events.
	AllTenants bool
}

// LogSocialBindLog appends one bind/unbind event row. It always uses the
// platform identity: OAuth sign-in runs on public routes with no tenant RLS
// session, and the explicit tenant_id on the row records the owner. Log writes
// must never fail the primary flow, so callers ignore the returned error.
func (r *TenantRepository) LogSocialBindLog(ctx context.Context, in SocialBindLogInput) error {
	event := truncate(strings.TrimSpace(in.Event), 32)
	if event == "" {
		return fmt.Errorf("social bind log requires an explicit event")
	}
	if event != SocialBindLogBind && event != SocialBindLogUnbind {
		return fmt.Errorf("unsupported social bind log event %q", event)
	}
	ip := truncate(strings.TrimSpace(in.IP), 64)
	// Same coarse label sys_login_log stores; the HTTP list localizes it.
	location := truncate(ipgeo.Lookup(ip), 255)
	return r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.ExecContext(ctx, sqlQuery("LogSocialBindLogInsert"),
			in.TenantID, event, in.ProviderID,
			truncate(strings.TrimSpace(in.ProviderType), 32),
			truncate(strings.TrimSpace(in.ProviderName), 128),
			in.UserID,
			truncate(strings.TrimSpace(in.Username), 64),
			truncate(strings.TrimSpace(in.ExternalUserID), 255),
			in.Success,
			truncate(strings.TrimSpace(in.FailureReason), 255),
			ip,
			location,
			truncate(strings.TrimSpace(in.UserAgent), 1000),
			truncate(strings.TrimSpace(in.DeviceName), 128),
			in.CreatedBy,
		)
		return err
	})
}

// ListSocialBindLogs returns one page of binding event rows. RLS scopes tenant
// requests to their own rows; a platform request reads through the bypass handle.
func (r *TenantRepository) ListSocialBindLogs(ctx context.Context, filter SocialBindLogFilter) ([]SocialBindLog, int64, error) {
	page, pageSize := normalizePage(filter.Page, filter.PageSize)
	event := strings.TrimSpace(filter.Event)
	providerType := strings.TrimSpace(filter.ProviderType)
	success := strings.TrimSpace(filter.Success)
	keyword := strings.TrimSpace(filter.Keyword)

	var (
		items []SocialBindLog
		total int64
	)
	run := r.sessionTx
	if filter.AllTenants {
		run = r.platformTx
	}
	err := run(ctx, func(ctx context.Context, tx *Tx) error {
		if err := tx.QueryRowContext(ctx, sqlQuery("ListSocialBindLogsCount"),
			event, providerType, success, keyword).Scan(&total); err != nil {
			return fmt.Errorf("count social bind logs: %w", err)
		}
		rows, err := tx.QueryContext(ctx, sqlQuery("ListSocialBindLogsRows"),
			event, providerType, success, keyword, pageSize, (page-1)*pageSize)
		if err != nil {
			return fmt.Errorf("list social bind logs: %w", err)
		}
		defer rows.Close()
		items = make([]SocialBindLog, 0, pageSize)
		for rows.Next() {
			var item SocialBindLog
			if err := rows.Scan(
				&item.ID, &item.TenantID, &item.Event, &item.ProviderID,
				&item.ProviderType, &item.ProviderName, &item.UserID, &item.Username,
				&item.ExternalUserID, &item.Success, &item.FailureReason,
				&item.IP, &item.Location, &item.UserAgent, &item.DeviceName, &item.CreatedAt, &item.CreatedBy,
			); err != nil {
				return fmt.Errorf("scan social bind log: %w", err)
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("iterate social bind logs: %w", err)
		}
		return nil
	})
	return items, total, err
}
