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
// is only meaningful for the daily trend (distinct user_id = UV).
type DashboardAccessCount struct {
	Label  string `json:"label"`
	Count  int64  `json:"count"`
	Unique int64  `json:"unique"`
}

// DashboardAccess holds the four access analytics charts, all fed by
// sys_page_view (PV / UV and user_agent buckets). The trend covers 30 days so
// the UI can switch between 7-day and 30-day views without another request.
type DashboardAccess struct {
	Trend     []DashboardAccessCount `json:"trend"`
	Hours     []DashboardAccessCount `json:"hours"`
	Terminals []DashboardAccessCount `json:"terminals"`
	Browsers  []DashboardAccessCount `json:"browsers"`
}

// DashboardLogin is a trimmed login row for the workbench (recent users /
// greeting meta). It deliberately omits audit-only fields so the dashboard can
// serve accounts without system:login-log:query.
type DashboardLogin struct {
	ID        uint64    `json:"id"`
	Username  string    `json:"username"`
	Nickname  string    `json:"Nickname"`
	IP        string    `json:"ip"`
	CreatedAt time.Time `json:"createdAt"`
}

// One row per account: the newest successful login wins, then order by time.
var dashboardRecentLoginsSQL = sqlQuery("StmtSelectSysLoginLog")

var dashboardLastLoginSQL = sqlQuery("StmtSelectSysLoginLog2")

var dashboardAccessTrendSQL = sqlQuery("StmtSelectGenerateSeries")

var dashboardAccessHoursSQL = sqlQuery("StmtSelectCreatedAt")

// Device buckets from page-view user agents: phones are split out first
// (iPhone / Android UAs also carry desktop tokens like "Mac OS X" and "Linux"),
// everything else is a PC.
var dashboardAccessTerminalsSQL = sqlQuery("StmtSelectAccessTerminals")

var dashboardAccessBrowsersSQL = sqlQuery("StmtSelectAccessBrowsers")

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
		rows, err := DBTX(ctx, r.db).QueryContext(ctx, query.sql)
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

// DashboardRecentLogins returns the newest successful login per username.
// Used by the workbench "recent users" card without the login-log permission.
func (r *AuthRepository) DashboardRecentLogins(ctx context.Context, limit int) ([]DashboardLogin, error) {
	if limit <= 0 {
		limit = 8
	}
	rows, err := DBTX(ctx, r.db).QueryContext(ctx, dashboardRecentLoginsSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("dashboard recent logins: %w", err)
	}
	defer rows.Close()

	items := make([]DashboardLogin, 0, limit)
	for rows.Next() {
		var item DashboardLogin
		var id int64
		if err := rows.Scan(&id, &item.Username, &item.Nickname, &item.IP, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan dashboard recent login: %w", err)
		}
		item.ID = uint64(id)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate dashboard recent logins: %w", err)
	}
	return items, nil
}

// DashboardLastLogin returns the caller's newest successful login, or nil when
// none exist. userID 0 skips the query (unauthenticated / missing claim).
func (r *AuthRepository) DashboardLastLogin(ctx context.Context, userID uint64) (*DashboardLogin, error) {
	if userID == 0 {
		return nil, nil
	}
	rows, err := DBTX(ctx, r.db).QueryContext(ctx, dashboardLastLoginSQL, userID)
	if err != nil {
		return nil, fmt.Errorf("dashboard last login: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var item DashboardLogin
	var id int64
	if err := rows.Scan(&id, &item.Username, &item.Nickname, &item.IP, &item.CreatedAt); err != nil {
		return nil, fmt.Errorf("scan dashboard last login: %w", err)
	}
	item.ID = uint64(id)
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &item, nil
}

// dashboardMemberTotalSQL counts the rows the member list shows for one tenant.
// The workbench card is "member total", so it must agree with the member list
// for every caller: disabled memberships are part of the list, and a super
// administrator sees the current tenant's total rather than a platform sum.
var dashboardMemberTotalSQL = sqlQuery("DashboardLastLoginSelectSysTenantMember")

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
		StorageBytes: int64(row.StorageBytes), UnreadNotices: int64(row.UnreadNotices),
		UnreadNotifications: int64(row.UnreadNotifications), UnreadMessages: int64(row.UnreadNotices + row.UnreadNotifications),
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
			if item.Success {
				trend.Success = item.Count
			} else {
				trend.Failure = item.Count
			}
		}
	}
	return summary, trends, nil
}
