package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// DashboardSummary is the counter block at the top of the workbench.
type DashboardSummary struct {
	Users               int64 `json:"users"`
	EnabledUsers        int64 `json:"enabledUsers"`
	OnlineSessions      int64 `json:"onlineSessions"`
	Departments         int64 `json:"departments"`
	Roles               int64 `json:"roles"`
	Files               int64 `json:"files"`
	StorageBytes        int64 `json:"storageBytes"`
	UnreadNotices       int64 `json:"unreadNotices"`
	UnreadNotifications int64 `json:"unreadNotifications"`
	UnreadMessages      int64 `json:"unreadMessages"`
	TodayLogins         int64 `json:"todayLogins"`
	TodayFailures       int64 `json:"todayFailures"`
}

// DashboardTrend is one day of the login trend chart.
type DashboardTrend struct {
	Date    string `json:"date"`
	Success int64  `json:"success"`
	Failure int64  `json:"failure"`
}

// DashboardAccessCount is one bucket of a workbench access chart. Labels are
// stable keys (MM-DD for the daily trend, HH for two-hour buckets, lowercase
// enum keys for terminals/browsers) so the frontend can localise them. Unique
// is only meaningful for the daily trend (distinct source IPs).
type DashboardAccessCount struct {
	Label  string `json:"label"`
	Count  int64  `json:"count"`
	Unique int64  `json:"unique"`
}

// DashboardAccess holds the four access analytics charts fed by sys_login_log.
// device_type/os/browser columns are legacy and never written, so terminals and
// browsers are derived from user_agent. The trend covers 30 days so the UI can
// switch between 7-day and 30-day views without another request.
type DashboardAccess struct {
	Trend     []DashboardAccessCount `json:"trend"`
	Hours     []DashboardAccessCount `json:"hours"`
	Terminals []DashboardAccessCount `json:"terminals"`
	Browsers  []DashboardAccessCount `json:"browsers"`
}

const dashboardAccessTrendSQL = `SELECT to_char(d.day, 'MM-DD') AS label,
  COUNT(l.id)::bigint AS count, COUNT(DISTINCT l.ip)::bigint AS unique_count
FROM generate_series(CURRENT_DATE - INTERVAL '29 days', CURRENT_DATE, INTERVAL '1 day') d(day)
LEFT JOIN sys_login_log l ON l.created_at >= d.day AND l.created_at < d.day + INTERVAL '1 day'
GROUP BY d.day ORDER BY d.day`

const dashboardAccessHoursSQL = `SELECT to_char((FLOOR(EXTRACT(HOUR FROM created_at) / 2) * 2)::int, 'FM00') AS label,
  COUNT(*)::bigint AS count, 0::bigint AS unique_count
FROM sys_login_log
WHERE created_at >= CURRENT_DATE - INTERVAL '6 days'
GROUP BY 1 ORDER BY 1`

// Device buckets: phones are split out first (iPhone / Android user agents also
// carry desktop tokens like "Mac OS X" and "Linux"), everything else is a PC.
const dashboardAccessTerminalsSQL = `SELECT CASE
  WHEN lower(user_agent) LIKE '%iphone%' THEN 'iphone'
  WHEN lower(user_agent) LIKE '%android%' THEN 'android'
  WHEN lower(user_agent) LIKE '%windows%' OR lower(user_agent) LIKE '%mac os x%'
    OR lower(user_agent) LIKE '%macintosh%' OR lower(user_agent) LIKE '%linux%'
    OR lower(user_agent) LIKE '%x11%' THEN 'pc'
  ELSE 'other' END AS label, COUNT(*)::bigint AS count, 0::bigint AS unique_count
FROM sys_login_log
WHERE created_at >= CURRENT_DATE - INTERVAL '6 days'
GROUP BY 1 ORDER BY 2 DESC`

const dashboardAccessBrowsersSQL = `SELECT CASE
  WHEN lower(user_agent) LIKE '%edg/%' OR lower(user_agent) LIKE '%edge/%' THEN 'edge'
  WHEN lower(user_agent) LIKE '%quark%' THEN 'quark'
  WHEN lower(user_agent) LIKE '%opr/%' OR lower(user_agent) LIKE '%opera%' THEN 'opera'
  WHEN lower(user_agent) LIKE '%firefox/%' THEN 'firefox'
  WHEN lower(user_agent) LIKE '%chrome/%' THEN 'chrome'
  WHEN lower(user_agent) LIKE '%safari/%' THEN 'safari'
  ELSE 'other' END AS label, COUNT(*)::bigint AS count, 0::bigint AS unique_count
FROM sys_login_log
WHERE created_at >= CURRENT_DATE - INTERVAL '6 days'
GROUP BY 1 ORDER BY 2 DESC`

// DashboardAccess loads the four access analytics datasets. Each query is
// independent; a failure aborts the whole block so the UI never shows a
// half-populated chart set.
func (r *AuthRepository) DashboardAccess(ctx context.Context) (DashboardAccess, error) {
	result := DashboardAccess{
		Trend: []DashboardAccessCount{}, Hours: []DashboardAccessCount{},
		Terminals: []DashboardAccessCount{}, Browsers: []DashboardAccessCount{},
	}
	queries := []struct {
		sql  string
		dest *[]DashboardAccessCount
	}{
		{dashboardAccessTrendSQL, &result.Trend},
		{dashboardAccessHoursSQL, &result.Hours},
		{dashboardAccessTerminalsSQL, &result.Terminals},
		{dashboardAccessBrowsersSQL, &result.Browsers},
	}
	for _, query := range queries {
		rows, err := r.db.QueryContext(ctx, query.sql)
		if err != nil {
			return DashboardAccess{}, fmt.Errorf("load dashboard access: %w", err)
		}
		for rows.Next() {
			var item DashboardAccessCount
			if err := rows.Scan(&item.Label, &item.Count, &item.Unique); err != nil {
				_ = rows.Close()
				return DashboardAccess{}, fmt.Errorf("scan dashboard access: %w", err)
			}
			*query.dest = append(*query.dest, item)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return DashboardAccess{}, fmt.Errorf("iterate dashboard access: %w", err)
		}
		_ = rows.Close()
	}
	return result, nil
}

// dashboardMemberTotalSQL counts the rows the member list shows for one tenant.
// The workbench card is "member total", so it must agree with the member list
// for every caller: disabled memberships are part of the list, and a super
// administrator sees the current tenant's total rather than a platform sum.
const dashboardMemberTotalSQL = `SELECT COUNT(*) FROM sys_tenant_member m
INNER JOIN sys_user u ON u.id = m.user_id AND u.deleted_at IS NULL
WHERE m.tenant_id = $1`

// Dashboard loads the summary counters and a fixed seven-day login trend. Days without logins are filled with zero so the chart never has gaps.
// Session and global-table counters follow tenantID; super admins pass allTenants
// to keep the platform-wide view. The member total is always the current tenant's
// member list total.
func (r *AuthRepository) Dashboard(ctx context.Context, userID uint64, tenantID uint64, allTenants bool) (DashboardSummary, []DashboardTrend, error) {
	var scope sql.NullInt64
	if !allTenants {
		scope = sql.NullInt64{Int64: int64(tenantID), Valid: true}
	}
	row, err := r.queries.GetDashboardSummary(ctx, sqlcstore.GetDashboardSummaryParams{
		TenantID: scope,
		UserID:   userID,
	})
	if err != nil {
		return DashboardSummary{}, nil, err
	}
	summary := DashboardSummary{
		Users: row.Users, EnabledUsers: row.EnabledUsers, OnlineSessions: row.OnlineSessions,
		Departments: row.Departments, Roles: row.Roles, Files: row.Files,
		StorageBytes: int64(row.StorageBytes), UnreadNotices: row.UnreadNotices,
		UnreadNotifications: row.UnreadNotifications, UnreadMessages: row.UnreadNotices + row.UnreadNotifications,
		TodayLogins: row.TodayLogins, TodayFailures: row.TodayFailures,
	}
	// The workbench card is "member total" and links to the member list, so it
	// always reports that list's total for the current tenant. The summary SQL
	// counts global accounts for super admins, so override it here; tenantID 0
	// means the caller has no tenant and therefore no member list.
	members := int64(0)
	if tenantID != 0 {
		if err := DBTX(ctx, r.db).QueryRowContext(ctx, dashboardMemberTotalSQL, tenantID).Scan(&members); err != nil {
			return DashboardSummary{}, nil, fmt.Errorf("dashboard member total: %w", err)
		}
	}
	summary.Users = members
	today := time.Now()
	trendMap := make(map[string]*DashboardTrend, 7)
	trends := make([]DashboardTrend, 7)
	for index, offset := 0, 6; offset >= 0; index, offset = index+1, offset-1 {
		date := today.AddDate(0, 0, -offset).Format("2006-01-02")
		trends[index] = DashboardTrend{Date: date}
		trendMap[date] = &trends[index]
	}
	rows, err := r.queries.ListLoginTrendLast7Days(ctx)
	if err != nil {
		return DashboardSummary{}, nil, err
	}
	for _, item := range rows {
		if trend := trendMap[item.Date]; trend != nil {
			if smallIntBool(item.Success) {
				trend.Success = item.Count
			} else {
				trend.Failure = item.Count
			}
		}
	}
	return summary, trends, nil
}
