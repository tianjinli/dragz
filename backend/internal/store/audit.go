package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/pkg/ipgeo"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// Session is one live refresh-token session as the 在线用户 / 令牌列表 shows it.
// Online-user rows are one Session per account (latest token); the token drawer
// lists every live Session for that account.
type Session struct {
	ID          uint64 `json:"id"`
	UserID      uint64 `json:"userId"`
	Username    string `json:"username"`
	Nickname    string `json:"Nickname"`
	DeviceID    string `json:"deviceId"`
	DeviceName  string `json:"deviceName"`
	LoginMethod string `json:"loginMethod"`
	IP          string `json:"ip"`
	// Location is an ipgeo message id (or empty for public IPs awaiting GeoIP).
	Location   string     `json:"location"`
	UserAgent  string     `json:"userAgent"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	// LastLoginAt is COALESCE(last_used_at, created_at) — the time the 在线用户
	// list labels “最后登录时间”.
	LastLoginAt time.Time `json:"lastLoginAt"`
	CreatedAt   time.Time `json:"createdAt"`
	// TokenCount is set on grouped online-user rows; zero on per-token rows.
	TokenCount uint64 `json:"tokenCount,omitempty"`
	// IsCurrent is true when this row is the caller's live refresh session
	// (matched from the refresh cookie or access JWT sid). Grouped online-user
	// rows leave it false unless the caller is that account's current session.
	IsCurrent bool `json:"isCurrent"`
}

// LoginLog is one login attempt, successful or not.
type LoginLog struct {
	ID            uint64    `json:"id"`
	UserID        *uint64   `json:"userId"`
	Username      string    `json:"username"`
	Nickname      string    `json:"Nickname"`
	LoginMethod   string    `json:"loginMethod"`
	Success       bool      `json:"success"`
	FailureReason string    `json:"failureReason"`
	IP            string    `json:"ip"`
	Location      string    `json:"location"`
	UserAgent     string    `json:"userAgent"`
	IsSuspicious  bool      `json:"isSuspicious"`
	CreatedAt     time.Time `json:"createdAt"`
}

type LoginLogFilter struct {
	Keyword  string
	Username string
	IP       string
	// LoginMethod matches sys_login_log.login_method exactly: "password" for
	// password sign-in, "oauth:<provider_type>" for social sign-in.
	LoginMethod string
	Success     *bool
	CreatedFrom *time.Time
	CreatedTo   *time.Time
	Page        int
	PageSize    int
}

// OperationLog is one audited write request. Permission holds the button code the guard enforced, which is why it survives on this table even though sys_menu.permission was deleted.
type OperationLog struct {
	ID         uint64  `json:"id"`
	UserID     *uint64 `json:"userId"`
	Username   string  `json:"username"`
	Module     string  `json:"module"`
	Action     string  `json:"action"`
	Permission string  `json:"permission"`
	Method     string  `json:"method"`
	Path       string  `json:"path"`
	// OperationContent is the localized label resolved from Permission via
	// perm.<code> (button source name as Chinese fallback). Method and Path
	// stay on the row so callers can still show the raw endpoint.
	OperationContent string `json:"operationContent"`
	// ModuleLabel and ActionLabel are the localized labels resolved from
	// operation.module.* / operation.action.*. They are the primary display
	// labels; Permission is recorded for authorization attribution only.
	ModuleLabel string `json:"moduleLabel"`
	ActionLabel string `json:"actionLabel"`
	TargetType  string `json:"targetType"`
	TargetID    string `json:"targetId"`
	// TargetName is the raw business name snapshot (user/role/notice name).
	// It is shown as-is and is never translated.
	TargetName string `json:"targetName"`
	RequestID  string `json:"requestId"`
	IP         string `json:"ip"`
	// UserAgent is the browser/device string captured at write time. Empty on
	// rows written before the list query started selecting it.
	UserAgent string `json:"userAgent,omitempty"`
	// Location is the ipgeo message id for IP (empty for public IPs awaiting
	// GeoIP), localized by the handler like the 在线用户 rows.
	Location     string          `json:"location,omitempty"`
	Success      bool            `json:"success"`
	StatusCode   int             `json:"statusCode"`
	DurationMS   int64           `json:"durationMs"`
	BeforeJSON   json.RawMessage `json:"before"`
	AfterJSON    json.RawMessage `json:"after"`
	ErrorCode    string          `json:"errorCode"`
	ErrorMessage string          `json:"errorMessage"`
	CreatedAt    time.Time       `json:"createdAt"`
}

// OperationLogInput is what the audit middleware hands to the repository.
type OperationLogInput struct {
	UserID       uint64
	Username     string
	Module       string
	Action       string
	Permission   string
	Method       string
	Path         string
	TargetType   string
	TargetID     string
	TargetName   string
	RequestID    string
	IP           string
	UserAgent    string
	Success      bool
	StatusCode   int
	DurationMS   int64
	BeforeJSON   json.RawMessage
	AfterJSON    json.RawMessage
	ErrorCode    string
	ErrorMessage string
}

// OnlineUserFilter is the search form for the grouped 在线用户 list.
type OnlineUserFilter struct {
	// TenantID scopes the list to one tenant's refresh tokens. nil = platform
	// view (super admins see every tenant), matching GetDashboardSummary.
	TenantID *uint64
	Username string
	Nickname string
	IP       string
	// LocationKinds comes from ipgeo.MatchKinds; nil = no location filter,
	// empty non-nil = filter text matched nothing (force zero rows).
	LocationKinds []ipgeo.Kind
	LoginFrom     *time.Time
	LoginTo       *time.Time
	Page          int
	PageSize      int
}

func nullInt64FromUint64(value *uint64) sql.NullInt64 {
	if value == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*value), Valid: true}
}

func onlineUserFilterParams(filter OnlineUserFilter, limit, offset int32) (
	sqlcstore.CountOnlineUsersFilteredParams,
	sqlcstore.ListOnlineUsersFilteredParams,
) {
	count := sqlcstore.CountOnlineUsersFilteredParams{
		TenantID:        nullInt64FromUint64(filter.TenantID),
		UsernamePattern: optionalPattern(filter.Username),
		NicknamePattern: optionalPattern(filter.Nickname),
		IpPattern:       optionalPattern(filter.IP),
		LoginFrom:       nullTimeFromPtr(filter.LoginFrom),
		LoginTo:         nullTimeFromPtr(filter.LoginTo),
	}
	if filter.LocationKinds != nil {
		if len(filter.LocationKinds) == 0 {
			count.LocationNone = sql.NullBool{Bool: true, Valid: true}
		} else {
			count.LocationAny = sql.NullBool{Bool: true, Valid: true}
			for _, kind := range filter.LocationKinds {
				switch kind {
				case ipgeo.KindPrivate:
					count.LocationPrivate = sql.NullBool{Bool: true, Valid: true}
				case ipgeo.KindLoopback:
					count.LocationLoopback = sql.NullBool{Bool: true, Valid: true}
				case ipgeo.KindLinkLocal:
					count.LocationLinkLocal = sql.NullBool{Bool: true, Valid: true}
				case ipgeo.KindUnspecified:
					count.LocationUnspecified = sql.NullBool{Bool: true, Valid: true}
				case ipgeo.KindPublic:
					count.LocationPublic = sql.NullBool{Bool: true, Valid: true}
				}
			}
		}
	}
	list := sqlcstore.ListOnlineUsersFilteredParams{
		Limit:               limit,
		Offset:              offset,
		TenantID:            count.TenantID,
		UsernamePattern:     count.UsernamePattern,
		NicknamePattern:     count.NicknamePattern,
		IpPattern:           count.IpPattern,
		LocationNone:        count.LocationNone,
		LocationAny:         count.LocationAny,
		LocationPrivate:     count.LocationPrivate,
		LocationLoopback:    count.LocationLoopback,
		LocationLinkLocal:   count.LocationLinkLocal,
		LocationUnspecified: count.LocationUnspecified,
		LocationPublic:      count.LocationPublic,
		LoginFrom:           count.LoginFrom,
		LoginTo:             count.LoginTo,
	}
	return count, list
}

// ListSessions returns one page of online users (one row per account, latest
// live refresh token) plus the total account count.
func (r *AuthRepository) ListSessions(ctx context.Context, filter OnlineUserFilter) ([]Session, int64, error) {
	page, pageSize := normalizePage(filter.Page, filter.PageSize)
	countArg, listArg := onlineUserFilterParams(filter, int32(pageSize), int32((page-1)*pageSize))
	total, err := r.queries.CountOnlineUsersFiltered(ctx, countArg)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.queries.ListOnlineUsersFiltered(ctx, listArg)
	if err != nil {
		return nil, 0, err
	}
	items := make([]Session, 0, len(rows))
	for _, row := range rows {
		items = append(items, sessionFromOnlineUser(row))
	}
	return items, total, nil
}

// ListUserSessions returns every live refresh token for one account. tenantID
// follows the online-users page: nil = platform view (all tenants).
func (r *AuthRepository) ListUserSessions(ctx context.Context, userID uint64, tenantID *uint64, keyword string, page, pageSize int) ([]Session, int64, error) {
	page, pageSize = normalizePage(page, pageSize)
	pattern := optionalPattern(keyword)
	tenant := nullInt64FromUint64(tenantID)
	total, err := r.queries.CountSessionsByUser(ctx, sqlcstore.CountSessionsByUserParams{
		UserID: userID, TenantID: tenant, KeywordPattern: pattern,
	})
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.queries.ListSessionsByUser(ctx, sqlcstore.ListSessionsByUserParams{
		UserID: userID, Limit: int32(pageSize), Offset: int32((page - 1) * pageSize), TenantID: tenant, KeywordPattern: pattern,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]Session, 0, len(rows))
	for _, row := range rows {
		items = append(items, sessionFromUserToken(row))
	}
	return items, total, nil
}

// SessionByID loads one refresh-token session by primary key (for ensuring the
// caller's current sid appears in the token drawer even if filters/paging omit it).
func (r *AuthRepository) SessionByID(ctx context.Context, sessionID uint64) (Session, error) {
	row, err := r.queries.GetSessionByID(ctx, int64(sessionID))
	if err != nil {
		if err == sql.ErrNoRows {
			return Session{}, ErrNotFound
		}
		return Session{}, err
	}
	lastUsed := nullTimePtr(row.LastUsedAt)
	return Session{
		ID: uint64(row.ID), UserID: row.UserID, Username: row.Username, Nickname: row.Nickname,
		DeviceID: row.DeviceID, DeviceName: row.DeviceName, LoginMethod: row.LoginMethod,
		IP: row.Ip, Location: ipgeo.Lookup(row.Ip), UserAgent: row.UserAgent, ExpiresAt: row.ExpiresAt,
		LastUsedAt: lastUsed, LastLoginAt: lastLoginAt(lastUsed, row.CreatedAt), CreatedAt: row.CreatedAt,
	}, nil
}

func sessionFromOnlineUser(row sqlcstore.ListOnlineUsersFilteredRow) Session {
	lastUsed := nullTimePtr(row.LastUsedAt)
	return Session{
		ID: uint64(row.ID), UserID: row.UserID, Username: row.Username, Nickname: row.Nickname,
		DeviceID: row.DeviceID, DeviceName: row.DeviceName, LoginMethod: row.LoginMethod,
		IP: row.Ip, Location: ipgeo.Lookup(row.Ip), UserAgent: row.UserAgent, ExpiresAt: row.ExpiresAt,
		LastUsedAt: lastUsed, LastLoginAt: lastLoginAt(lastUsed, row.CreatedAt), CreatedAt: row.CreatedAt,
		TokenCount: row.TokenCount,
	}
}

func sessionFromUserToken(row sqlcstore.ListSessionsByUserRow) Session {
	lastUsed := nullTimePtr(row.LastUsedAt)
	return Session{
		ID: uint64(row.ID), UserID: row.UserID, Username: row.Username, Nickname: row.Nickname,
		DeviceID: row.DeviceID, DeviceName: row.DeviceName, LoginMethod: row.LoginMethod,
		IP: row.Ip, Location: ipgeo.Lookup(row.Ip), UserAgent: row.UserAgent, ExpiresAt: row.ExpiresAt,
		LastUsedAt: lastUsed, LastLoginAt: lastLoginAt(lastUsed, row.CreatedAt), CreatedAt: row.CreatedAt,
	}
}

func lastLoginAt(lastUsed *time.Time, createdAt time.Time) time.Time {
	if lastUsed != nil {
		return *lastUsed
	}
	return createdAt
}

// RevokeSession revokes one session. The refresh token stops working, and the
// user's token version moves so the access token of that login is rejected
// immediately instead of remaining valid until it expires.
func (r *AuthRepository) RevokeSession(ctx context.Context, sessionID uint64, reason string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	userID, err := q.RevokeSession(ctx, sqlcstore.RevokeSessionParams{
		RevokeReason: reason, ID: int64(sessionID),
	})
	if err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if err := q.BumpUserTokenVersion(ctx, int64(userID)); err != nil {
		return err
	}
	return tx.Commit()
}

// RevokeSessions revokes many sessions in one transaction and bumps token_version
// once per affected user so their current access tokens die immediately.
func (r *AuthRepository) RevokeSessions(ctx context.Context, sessionIDs []uint64, reason string) (int, error) {
	if len(sessionIDs) == 0 {
		return 0, nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	rows, err := q.RevokeSessionsByIDs(ctx, sqlcstore.RevokeSessionsByIDsParams{
		RevokeReason: reason, Ids: sessionIDs,
	})
	if err != nil {
		return 0, err
	}
	seen := make(map[uint64]struct{}, len(rows))
	for _, row := range rows {
		if _, ok := seen[row.UserID]; ok {
			continue
		}
		seen[row.UserID] = struct{}{}
		if err := q.BumpUserTokenVersion(ctx, int64(row.UserID)); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(rows), nil
}

// ListLoginLogs returns one page of login attempts plus the total count.
func (r *AuthRepository) ListLoginLogs(ctx context.Context, filter LoginLogFilter) ([]LoginLog, int64, error) {
	page, pageSize := normalizePage(filter.Page, filter.PageSize)
	params := sqlcstore.CountLoginLogsFilteredParams{
		KeywordPattern:  optionalPattern(filter.Keyword),
		UsernamePattern: optionalPattern(filter.Username),
		IpPattern:       optionalPattern(filter.IP),
		LoginMethod:     optionalString(filter.LoginMethod),
		Success:         optionalBoolFilter(filter.Success),
		CreatedFrom:     nullTimeFromPtr(filter.CreatedFrom),
		CreatedTo:       nullTimeFromPtr(filter.CreatedTo),
	}
	total, err := r.queries.CountLoginLogsFiltered(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.queries.ListLoginLogsFiltered(ctx, sqlcstore.ListLoginLogsFilteredParams{
		Limit: int32(pageSize), Offset: int32((page - 1) * pageSize),
		KeywordPattern: params.KeywordPattern, UsernamePattern: params.UsernamePattern,
		IpPattern: params.IpPattern, LoginMethod: params.LoginMethod, Success: params.Success,
		CreatedFrom: params.CreatedFrom, CreatedTo: params.CreatedTo,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]LoginLog, 0, len(rows))
	for _, row := range rows {
		location := row.Location
		if location == "" {
			location = ipgeo.Lookup(row.Ip)
		}
		items = append(items, LoginLog{
			ID: uint64(row.ID), UserID: nullInt64Ptr(row.UserID), Username: row.Username,
			Nickname: row.Nickname, LoginMethod: row.LoginMethod, Success: row.Success,
			FailureReason: row.FailureReason, IP: row.Ip, Location: location, UserAgent: row.UserAgent,
			IsSuspicious: row.IsSuspicious, CreatedAt: row.CreatedAt,
		})
	}
	return items, total, nil
}

// RouteLabel is one button permission code plus its source-language label.
// Method/Path remain on the row for catalog completeness but operation-log
// labeling keys only on Code.
type RouteLabel struct {
	Code   string
	Name   string
	Method string
	Path   string
}

// RouteLabels returns button codes and source-language names used as the
// Chinese fallback when labeling operation logs via perm.<code>.
func (r *AuthRepository) RouteLabels(ctx context.Context) ([]RouteLabel, error) {
	rows, err := r.queries.ListButtonRouteLabels(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]RouteLabel, 0, len(rows))
	for _, row := range rows {
		items = append(items, RouteLabel{
			Code: row.Code, Name: row.Name, Method: row.Method, Path: row.Path,
		})
	}
	return items, nil
}

// OperationLogFilter is the search form for the 操作日志 list.
type OperationLogFilter struct {
	Keyword  string
	Module   string
	Action   string
	Username string
	IP       string
	Success  *bool
	// Permissions are the permission codes whose display label matched the
	// 操作内容 search text. nil = no filter; empty non-nil = nothing matched
	// (forced zero rows via permission = ANY('{}')).
	Permissions []string
	// ValidModules / ValidActions are the auditlog catalogues, passed to SQL
	// so its normalization cannot drift from the Go catalogue.
	ValidModules []string
	ValidActions []string
	CreatedFrom  *time.Time
	CreatedTo    *time.Time
	Page         int
	PageSize     int
}

// ListOperationLogs returns one page of audited requests plus the total count.
func (r *AuthRepository) ListOperationLogs(ctx context.Context, filter OperationLogFilter) ([]OperationLog, int64, error) {
	page, pageSize := normalizePage(filter.Page, filter.PageSize)
	params := sqlcstore.CountOperationLogsFilteredParams{
		KeywordPattern:  optionalPattern(filter.Keyword),
		Module:          optionalString(filter.Module),
		Action:          optionalString(filter.Action),
		Success:         optionalBoolFilter(filter.Success),
		UsernamePattern: optionalPattern(filter.Username),
		IpPattern:       optionalPattern(filter.IP),
		Permissions:     filter.Permissions,
		ValidModules:    filter.ValidModules,
		ValidActions:    filter.ValidActions,
		CreatedFrom:     nullTimeFromPtr(filter.CreatedFrom),
		CreatedTo:       nullTimeFromPtr(filter.CreatedTo),
	}
	total, err := r.queries.CountOperationLogsFiltered(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.queries.ListOperationLogsFiltered(ctx, sqlcstore.ListOperationLogsFilteredParams{
		Limit: int32(pageSize), Offset: int32((page - 1) * pageSize),
		KeywordPattern: params.KeywordPattern, Module: params.Module, Action: params.Action, Success: params.Success,
		UsernamePattern: params.UsernamePattern, IpPattern: params.IpPattern,
		Permissions: params.Permissions, ValidModules: params.ValidModules,
		ValidActions: params.ValidActions,
		CreatedFrom:  params.CreatedFrom, CreatedTo: params.CreatedTo,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]OperationLog, 0, len(rows))
	for _, row := range rows {
		items = append(items, OperationLog{
			ID: uint64(row.ID), UserID: nullInt64Ptr(row.UserID), Username: row.Username,
			Module: row.Module, Action: row.Action, Permission: row.Permission, Method: row.Method,
			Path: row.Path, TargetType: row.TargetType, TargetID: row.TargetID, TargetName: row.TargetName,
			RequestID: row.RequestID,
			IP:        row.Ip, UserAgent: row.UserAgent, Location: ipgeo.Lookup(row.Ip),
			Success: row.Success, StatusCode: int(row.StatusCode),
			DurationMS: int64(row.DurationMs), BeforeJSON: rawFromNull(row.BeforeJson), AfterJSON: rawFromNull(row.AfterJson),
			ErrorCode: row.ErrorCode, ErrorMessage: row.ErrorMessage, CreatedAt: row.CreatedAt,
		})
	}
	return items, total, nil
}

// insertOperationLogParams assembles the sqlc parameter set shared by both
// write paths below.
func insertOperationLogParams(input OperationLogInput) sqlcstore.InsertOperationLogParams {
	return sqlcstore.InsertOperationLogParams{
		UserID: input.UserID, Username: input.Username, Module: input.Module, Action: input.Action,
		Permission: input.Permission, Method: input.Method, Path: input.Path, TargetType: input.TargetType,
		TargetID: input.TargetID, TargetName: input.TargetName, RequestID: input.RequestID,
		Ip: input.IP, UserAgent: input.UserAgent,
		Success: input.Success, StatusCode: int32(input.StatusCode),
		DurationMs: uint64(input.DurationMS), BeforeJson: jsonNullRaw(input.BeforeJSON),
		AfterJson: jsonNullRaw(input.AfterJSON), ErrorCode: input.ErrorCode, ErrorMessage: input.ErrorMessage,
	}
}

// InsertOperationLog appends one audited request on the caller's current
// connection (transaction when the ctx carries one).
func (r *AuthRepository) InsertOperationLog(ctx context.Context, input OperationLogInput) error {
	return r.queries.InsertOperationLog(ctx, insertOperationLogParams(input))
}

// InsertOperationLogStandalone appends the audit row on its own short
// transaction instead of the caller's business transaction: a rolled-back
// request (5xx) must not erase the record of the attempt — failed operations
// are exactly what an audit trail exists for. The tenant session is rebuilt
// from ctx so the RLS WITH CHECK and tenant-fill trigger still hold.
func (r *AuthRepository) InsertOperationLogStandalone(ctx context.Context, input OperationLogInput) error {
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	logCtx := ctxkey.WithTenantID(context.Background(), tenantID)
	if tenantID == 0 {
		// Platform-view caller with no resolved tenant: the row lands in the
		// historical bucket (default 1) and RLS must not reject it.
		logCtx = ctxkey.WithRLSBypass(logCtx, true)
	}
	logCtx, cancel := context.WithTimeout(logCtx, 5*time.Second)
	defer cancel()
	tx, err := r.db.BeginTx(logCtx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.qtx(tx).InsertOperationLog(logCtx, insertOperationLogParams(input)); err != nil {
		return err
	}
	return tx.Commit()
}
