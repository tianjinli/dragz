package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// UserListFilter is the query string of the user list. Scope carries the caller's data scope; nil means unrestricted.
type UserListFilter struct {
	Keyword      string
	DepartmentID uint64
	Enabled      *bool
	// SocialBound filters accounts with (true) or without (false) any social
	// binding. SocialProvider narrows to accounts bound to that provider type.
	SocialBound    *bool
	SocialProvider string
	CreatedFrom    *time.Time
	CreatedTo      *time.Time
	Page           int
	PageSize       int
	Scope          *DataScope
	// AllTenants lists every global account for the platform user console.
	// sys_tenant_member is RLS-protected, so the query runs on the platform
	// identity: membership counts span tenants and the tenant membership flag
	// still refers to the caller's current tenant.
	AllTenants bool
}

// NamedRef is a preset row a user row points at — its department, one of its
// roles or positions. Code is what the translation record is keyed by
// ("dept.<code>", "role.<code>", "post.<code>"); Name is the source text the
// owning table holds and the fallback when a language has no translation.
type NamedRef struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// PositionRef is a position reference that travels with its enabled flag.
// A position's enabled is an assignability switch, not a revoke: a disabled
// position stays assigned to the members who already hold it, so list and
// profile payloads carry the flag and the UI marks it inactive. Dropping the
// row instead would hide a fact the delete guard still counts.
type PositionRef struct {
	ID      uint64 `json:"id"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// UserSocialBinding is one social account bound to a local user. It feeds the
// 社交绑定 column and the edit drawer's binding section in 用户管理.
type UserSocialBinding struct {
	ID               uint64     `json:"id"`
	ProviderType     string     `json:"providerType"`
	ProviderName     string     `json:"providerName"`
	ExternalUserID   string     `json:"externalUserId"`
	ExternalUsername string     `json:"externalUsername"`
	ExternalEmail    string     `json:"externalEmail"`
	BoundAt          time.Time  `json:"boundAt"`
	LastLoginAt      *time.Time `json:"lastLoginAt"`
}

// UserListItem is one row of the user list.
type UserListItem struct {
	ID                 uint64     `json:"id"`
	DepartmentID       *uint64    `json:"departmentId"`
	DepartmentName     string     `json:"departmentName"`
	Username           string     `json:"username"`
	Nickname           string     `json:"Nickname"`
	Email              string     `json:"email"`
	Mobile             string     `json:"mobile"`
	Gender             int8       `json:"gender"`
	Enabled            bool       `json:"enabled"`
	AvatarFileID       *uint64    `json:"avatarFileId"`
	IsSuperAdmin       bool       `json:"isSuperAdmin"`
	MustChangePassword bool       `json:"mustChangePassword"`
	RoleNames          string     `json:"roleNames"`
	PositionNames      string     `json:"positionNames"`
	LastLoginAt        *time.Time `json:"lastLoginAt"`
	LastLoginIP        string     `json:"lastLoginIp"`
	CreatedAt          time.Time  `json:"createdAt"`
	// MembershipCount counts every tenant membership row, disabled included:
	// a disabled member is still bound and cannot be deleted globally.
	MembershipCount uint64 `json:"membershipCount"`
	// TenantMember reports an active membership in the caller's current
	// tenant. It gates the tenant-scoped edit/status/reset actions.
	TenantMember bool `json:"tenantMember"`
	// SocialBindings lists the account's social bindings; empty when none.
	SocialBindings []UserSocialBinding `json:"socialBindings"`

	// Preset references, not part of the payload: the handler uses them to
	// render DepartmentName/RoleNames/PositionNames in the request language.
	DepartmentCode string     `json:"-"`
	Roles          []NamedRef `json:"-"`
	Positions      []NamedRef `json:"-"`
}

// NoticeTargetUser is the minimal row the notice audience picker needs.
type NoticeTargetUser struct {
	ID       uint64
	Username string
	Nickname string
}

// ListNoticeTargetUsers returns every account of the current tenant for the
// notice audience picker. It skips the user list's paging and data scope on
// purpose: the picker must offer all colleagues — the tenant's super
// administrator included — and it is gated by the notice permission alone.
func (r *AuthRepository) ListNoticeTargetUsers(ctx context.Context, keyword string) ([]NoticeTargetUser, error) {
	rows, err := r.queries.ListNoticeTargetUsers(ctx, sqlcstore.ListNoticeTargetUsersParams{
		TenantID:       tenantFilter(ctx),
		KeywordPattern: optionalPattern(keyword),
	})
	if err != nil {
		return nil, err
	}
	items := make([]NoticeTargetUser, 0, len(rows))
	for _, row := range rows {
		items = append(items, NoticeTargetUser{
			ID:       uint64(row.ID),
			Username: row.Username,
			Nickname: row.Nickname,
		})
	}
	return items, nil
}

// UserDetail is a list row plus the fields only the edit form needs.
type UserDetail struct {
	UserListItem
	Remark      string   `json:"remark"`
	RoleIDs     []uint64 `json:"roleIds"`
	PositionIDs []uint64 `json:"positionIds"`
	// AdminTenantNames lists the tenants where the account is an active
	// administrator. Filled only in the platform view: a tenant administrator
	// must not learn which other tenants an account belongs to. It feeds the
	// disable confirmation; guardLastTenantAdmin is the enforcing check.
	AdminTenantNames []string `json:"adminTenantNames,omitempty"`
}

// parseNamedRefs reads the JSON array the list query builds for a user's roles
// or positions. A malformed value yields no refs, which leaves the aggregated
// source names in place rather than dropping them.
func parseNamedRefs(raw string) []NamedRef {
	if raw == "" {
		return nil
	}
	var refs []NamedRef
	if json.Unmarshal([]byte(raw), &refs) != nil {
		return nil
	}
	return refs
}

// parseSocialBindings reads the JSON array the list query aggregates for a
// user's social bindings. A malformed value yields an empty list.
func parseSocialBindings(raw string) []UserSocialBinding {
	bindings := []UserSocialBinding{}
	if raw == "" {
		return bindings
	}
	if json.Unmarshal([]byte(raw), &bindings) != nil {
		return []UserSocialBinding{}
	}
	if bindings == nil {
		return []UserSocialBinding{}
	}
	return bindings
}

// listUserSocialBindings loads the bindings of one account for the edit
// drawer. It returns the same shape as the list aggregate so both payloads
// agree, including the empty slice for an account with no bindings.
func (r *AuthRepository) listUserSocialBindings(ctx context.Context, userID uint64) ([]UserSocialBinding, error) {
	rows, err := r.queries.ListUserSocialBindings(ctx, userID)
	if err != nil {
		return nil, err
	}
	bindings := make([]UserSocialBinding, 0, len(rows))
	for _, row := range rows {
		bindings = append(bindings, UserSocialBinding{
			ID:               uint64(row.ID),
			ProviderType:     row.ProviderType,
			ProviderName:     row.ProviderName,
			ExternalUserID:   row.ExternalUserID,
			ExternalUsername: row.ExternalUsername,
			ExternalEmail:    row.ExternalEmail,
			BoundAt:          row.BoundAt,
			LastLoginAt:      nullTimePtr(row.LastLoginAt),
		})
	}
	return bindings, nil
}

// SaveUserInput is the payload shared by create and update. Update ignores Username and PasswordHash: neither can be changed after creation.
type SaveUserInput struct {
	DepartmentID       *uint64
	Username           string
	PasswordHash       string
	Nickname           string
	Email              string
	Mobile             string
	Gender             int8
	Enabled            bool
	MustChangePassword bool
	Remark             string
	RoleIDs            []uint64
	PositionIDs        []uint64
}

// ListUsers returns one page of users plus the total count. The data scope is applied in SQL, not in Go, so pagination stays correct.
func (r *AuthRepository) ListUsers(ctx context.Context, filter UserListFilter) ([]UserListItem, int64, error) {
	filter.Page, filter.PageSize = normalizePage(filter.Page, filter.PageSize)
	if filter.AllTenants {
		return r.listUsersAllTenants(ctx, filter)
	}
	return r.listUsersWithQueries(ctx, r.queries, filter)
}

// listUsersAllTenants serves the platform user console. The request transaction
// is dropped so the query runs on the cross-tenant identity with RLS bypass:
// membership_count must see every tenant or the delete guard would let an
// account with another tenant's membership be soft deleted.
func (r *AuthRepository) listUsersAllTenants(ctx context.Context, filter UserListFilter) ([]UserListItem, int64, error) {
	db := r.platformHandle()
	if db == nil {
		return nil, 0, ErrNotFound
	}
	ctx = ctxkey.WithRLSBypass(ctxkey.WithoutTx(ctx), true)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	items, total, err := r.listUsersWithQueries(ctx, r.qtx(tx), filter)
	if err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *AuthRepository) listUsersWithQueries(ctx context.Context, q *sqlcstore.Queries, filter UserListFilter) ([]UserListItem, int64, error) {
	scopeAll := filter.Scope == nil || filter.Scope.All
	var selfUserID sql.NullInt64
	departmentIDs := []uint64{}
	if !scopeAll {
		selfUserID = optionalUint64Null(filter.Scope.SelfUserID)
		departmentIDs = uint64SliceOrEmpty(filter.Scope.DepartmentIDs)
	}
	tenantID := tenantFilter(ctx)
	if filter.AllTenants {
		// Platform view: no tenant membership filter, no department scope.
		scopeAll = true
		selfUserID = sql.NullInt64{}
		departmentIDs = []uint64{}
		tenantID = sql.NullInt64{}
	}
	params := sqlcstore.CountUsersFilteredParams{
		TenantID:       tenantID,
		KeywordPattern: optionalPattern(filter.Keyword),
		DepartmentID:   optionalUint64Null(filter.DepartmentID),
		Enabled:        optionalBool(filter.Enabled),
		CreatedFrom:    nullTimeFromPtr(filter.CreatedFrom),
		CreatedTo:      nullTimeFromPtr(filter.CreatedTo),
		SocialBound:    optionalBool(filter.SocialBound),
		SocialProvider: optionalString(filter.SocialProvider),
		ScopeAll:       scopeAll,
		SelfUserID:     selfUserID,
		DepartmentIds:  departmentIDs,
	}
	total, err := q.CountUsersFiltered(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.ListUsersFiltered(ctx, sqlcstore.ListUsersFilteredParams{
		Limit: int32(filter.PageSize), Offset: int32((filter.Page - 1) * filter.PageSize),
		// tenant_id is the list filter (NULL in the platform view), while
		// current_tenant_id is the caller's tenant used by tenant_member.
		CurrentTenantID: tenantFilter(ctx),
		TenantID:        params.TenantID,
		KeywordPattern:  params.KeywordPattern, DepartmentID: params.DepartmentID, Enabled: params.Enabled,
		CreatedFrom: params.CreatedFrom, CreatedTo: params.CreatedTo,
		SocialBound: params.SocialBound, SocialProvider: params.SocialProvider,
		ScopeAll: params.ScopeAll, SelfUserID: params.SelfUserID, DepartmentIds: params.DepartmentIds,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]UserListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, UserListItem{
			ID: uint64(row.ID), DepartmentID: nullInt64Ptr(row.DepartmentID),
			DepartmentName: row.DepartmentName, Username: row.Username, Nickname: row.Nickname,
			Email: row.Email, Mobile: row.Mobile, Gender: int8(row.Gender), Enabled: row.Enabled,
			AvatarFileID: nullInt64Ptr(row.AvatarFileID),
			IsSuperAdmin: row.IsSuperAdmin, MustChangePassword: row.MustChangePassword,
			RoleNames: row.RoleNames, PositionNames: row.PositionNames,
			DepartmentCode: row.DepartmentCode,
			Roles:          parseNamedRefs(row.Roles),
			Positions:      parseNamedRefs(row.Positions),
			LastLoginAt:    nullTimePtr(row.LastLoginAt), LastLoginIP: row.LastLoginIp, CreatedAt: row.CreatedAt,
			MembershipCount: row.MembershipCount, TenantMember: row.TenantMember,
			SocialBindings: parseSocialBindings(row.SocialBindings),
		})
	}
	return items, total, nil
}

// UserDetail loads one user together with its role and position assignments.
func (r *AuthRepository) UserDetail(ctx context.Context, userID uint64) (UserDetail, error) {
	row, err := r.queries.GetUserDetail(ctx, sqlcstore.GetUserDetailParams{
		ID: int64(userID), TenantID: tenantFilter(ctx),
	})
	if err != nil {
		return UserDetail{}, err
	}
	detail := UserDetail{
		UserListItem: UserListItem{
			ID: uint64(row.ID), DepartmentID: nullInt64Ptr(row.DepartmentID),
			DepartmentName: row.DepartmentName, DepartmentCode: row.DepartmentCode,
			Username: row.Username, Nickname: row.Nickname,
			Email: row.Email, Mobile: row.Mobile, Gender: int8(row.Gender), Enabled: row.Enabled,
			IsSuperAdmin: row.IsSuperAdmin, MustChangePassword: row.MustChangePassword,
			LastLoginAt: nullTimePtr(row.LastLoginAt), LastLoginIP: row.LastLoginIp, CreatedAt: row.CreatedAt,
		},
		Remark: row.Remark,
	}
	detail.RoleIDs, err = r.queries.ListUserRoleIDs(ctx, userID)
	if err != nil {
		return UserDetail{}, err
	}
	detail.PositionIDs, err = r.queries.ListUserPositionIDs(ctx, userID)
	if err != nil {
		return detail, err
	}
	detail.SocialBindings, err = r.listUserSocialBindings(ctx, userID)
	if err != nil {
		return detail, err
	}
	// Only the platform console gets the cross-tenant admin picture; tenant
	// view callers stay blind to other tenancies by design.
	if tenantID, _ := ctxkey.TenantIDFrom(ctx); tenantID == 0 {
		detail.AdminTenantNames, err = r.activeAdminTenantNames(ctx, userID)
	}
	return detail, err
}

// UserTenant is one tenant membership row of a global account. Disabled
// memberships are included so the list matches UserListItem.MembershipCount.
type UserTenant struct {
	TenantID      uint64    `json:"tenantId"`
	TenantCode    string    `json:"tenantCode"`
	TenantName    string    `json:"tenantName"`
	TenantEnabled bool      `json:"tenantEnabled"`
	TenantDeleted bool      `json:"tenantDeleted"`
	MemberEnabled bool      `json:"memberEnabled"`
	IsTenantAdmin bool      `json:"isTenantAdmin"`
	JoinedAt      time.Time `json:"joinedAt"`
}

// ListUserTenants returns every tenant the account is bound to, disabled
// memberships and disabled tenants included. It runs on the platform identity
// with RLS bypass, mirroring listUsersAllTenants, so the platform console can
// show affiliations across tenants.
func (r *AuthRepository) ListUserTenants(ctx context.Context, userID uint64) ([]UserTenant, error) {
	db := r.platformHandle()
	if db == nil {
		return nil, ErrNotFound
	}
	bctx := ctxkey.WithRLSBypass(ctxkey.WithoutTx(ctx), true)
	tx, err := db.BeginTx(bctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := r.qtx(tx).ListUserTenants(bctx, userID)
	if err != nil {
		return nil, err
	}
	items := make([]UserTenant, 0, len(rows))
	for _, row := range rows {
		items = append(items, UserTenant{
			TenantID:      uint64(row.TenantID),
			TenantCode:    row.TenantCode,
			TenantName:    row.TenantName,
			TenantEnabled: row.TenantLive.Bool && row.TenantEnabled,
			TenantDeleted: !row.TenantLive.Bool,
			MemberEnabled: row.MemberEnabled,
			IsTenantAdmin: row.IsTenantAdmin,
			JoinedAt:      row.CreatedAt,
		})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return items, nil
}

// activeAdminTenantNames lists the tenants where the account is an active
// administrator. It runs on the platform identity with RLS bypass, mirroring
// listUsersAllTenants: a plain tenant session would only see the caller's
// tenant, which defeats the whole warning.
func (r *AuthRepository) activeAdminTenantNames(ctx context.Context, userID uint64) ([]string, error) {
	db := r.platformHandle()
	if db == nil {
		return nil, nil
	}
	bctx := ctxkey.WithRLSBypass(ctxkey.WithoutTx(ctx), true)
	tx, err := db.BeginTx(bctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := r.qtx(tx).ListActiveAdminTenants(bctx, userID)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return names, nil
}

// CreateUser inserts the account, its role/position assignments, and the
// tenant membership in one transaction.
//
// Seat metering happens inside that transaction: a tenant that meters seats
// cannot create another member once the quota is full, and a later failure in
// the same transaction gives the seat back. Tenants without a seats quota row
// are unlimited.
//
// sys_user is a global account row; sys_tenant_member is what makes the account
// visible inside one tenant. Writing the member row here is what stops a new
// user from being created globally and then belonging to nobody.
func (r *AuthRepository) CreateUser(ctx context.Context, input SaveUserInput) (uint64, error) {
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	// Bind the transaction to ctx so every helper below — including the quota
	// consumption, which reads and writes sys_tenant_quota through the tenant
	// repository — runs on this transaction instead of the pool.
	txCtx := ctxkey.WithTx(ctx, tx.Tx)

	if tenantID != 0 {
		if err := NewTenantRepository(r.db).ConsumeQuotaIfConfigured(txCtx, tenantID, "seats", 1); err != nil {
			return 0, err
		}
	}

	q := r.qtx(tx)
	userID, err := q.CreateUser(txCtx, sqlcstore.CreateUserParams{
		Username:     input.Username,
		PasswordHash: input.PasswordHash, Nickname: input.Nickname, Email: input.Email,
		Mobile: input.Mobile, Gender: int16(input.Gender), Enabled: input.Enabled,
		MustChangePassword: input.MustChangePassword, Remark: input.Remark,
		CreatedBy: actorID(ctx),
	})
	if err != nil {
		return 0, wrapDuplicate(err)
	}
	if err := replaceUserRelations(txCtx, tx, q, uint64(userID), input.RoleIDs, input.PositionIDs, false); err != nil {
		return 0, err
	}
	if tenantID != 0 {
		// Create: every association is new, so a chosen department must be
		// enabled (missing or out-of-tenant ids are rejected as well).
		if input.DepartmentID != nil && *input.DepartmentID > 0 {
			if err := assertDepartmentEnabled(txCtx, tx, *input.DepartmentID); err != nil {
				return 0, err
			}
		}
		if err := addTenantMember(txCtx, tx, tenantID, uint64(userID), input.DepartmentID); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return uint64(userID), nil
}

// addTenantMember links a global account to one tenant. It is idempotent so a
// retried create cannot fail on the (tenant_id, user_id) primary key.
func addTenantMember(ctx context.Context, tx *Tx, tenantID, userID uint64, departmentID *uint64) error {
	// ON CONFLICT must not flip enabled: a retried create (or linking an
	// existing account) would otherwise silently re-enable a membership an
	// administrator had disabled on the member page.
	_, err := tx.ExecContext(ctx, sqlQuery("addTenantMemberInsertSysTenantMember"),
		tenantID, userID, ptrUint64Null(departmentID), actorID(ctx))
	return err
}

// requireTenantMember rejects work on an account that is not a member of the
// caller's tenant. Disabled memberships count: an administrator must still be
// able to edit, re-enable, reset or delete a disabled member.
//
// sys_user is a global account table: the row carries no tenant_id and is not
// protected by row-level security. An id alone must therefore never authorise a
// write, otherwise one tenant's administrator could edit, disable, or reset the
// password of another tenant's account by guessing an id. A zero tenant means
// the platform view and is allowed.
func (r *AuthRepository) requireTenantMember(ctx context.Context, q *sqlcstore.Queries, userID uint64) error {
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	if tenantID == 0 {
		return nil
	}
	ok, err := q.TenantMemberExists(ctx, sqlcstore.TenantMemberExistsParams{
		TenantID: tenantID, UserID: userID,
	})
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// UpdateUser rewrites the profile and the assignments in one transaction, and revokes refresh tokens when the account is disabled.
func (r *AuthRepository) UpdateUser(ctx context.Context, userID uint64, input SaveUserInput) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if err := r.requireTenantMember(ctx, q, userID); err != nil {
		return err
	}
	if !input.Enabled {
		tenantID, _ := ctxkey.TenantIDFrom(ctx)
		if err := guardLastTenantAdmin(ctx, tx, tenantID, userID); err != nil {
			return err
		}
	}
	affected, err := q.UpdateUser(ctx, sqlcstore.UpdateUserParams{
		Nickname: input.Nickname,
		Email:    input.Email, Mobile: input.Mobile, Gender: int16(input.Gender),
		Enabled: input.Enabled, MustChangePassword: input.MustChangePassword,
		Remark: input.Remark, ID: int64(userID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrUserProtected
	}
	if err := replaceUserRelations(ctx, tx, q, userID, input.RoleIDs, input.PositionIDs, true); err != nil {
		return err
	}
	// Users page role replace bypasses UpdateMember; keep the built-in
	// tenant_admin grant tied to is_tenant_admin so an admin edit cannot
	// empty the sidebar.
	if tenantID, ok := ctxkey.TenantIDFrom(ctx); ok && tenantID != 0 {
		var admin bool
		err := tx.QueryRowContext(ctx, sqlQuery("UpdateUserSelectSysTenantMember"), tenantID, userID).Scan(&admin)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			if err := syncTenantAdminRoleGrant(ctx, tx, tenantID, userID, admin); err != nil {
				return err
			}
		}
	}
	// Department diff: an unchanged department may stay even if it was
	// disabled since; only a CHANGED department must be enabled. The old value
	// is read from the membership row, never trusted from the client.
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	if tenantID != 0 && input.DepartmentID != nil && *input.DepartmentID > 0 {
		var oldDepartment sql.NullInt64
		if err := tx.QueryRowContext(ctx, sqlQuery("UpdateUserSelectSysTenantMember2"), tenantID, userID).Scan(&oldDepartment); err != nil &&
			!errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !oldDepartment.Valid || oldDepartment.Int64 != int64(*input.DepartmentID) {
			if err := assertDepartmentEnabled(ctx, tx, *input.DepartmentID); err != nil {
				return err
			}
		}
	}
	if err := r.syncMemberDepartment(ctx, q, userID, input.DepartmentID); err != nil {
		return err
	}
	if !input.Enabled {
		if err := q.RevokeAllUserRefreshTokens(ctx, sqlcstore.RevokeAllUserRefreshTokensParams{
			RevokeReason: "user disabled", UserID: userID,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// syncMemberDepartment keeps the membership row's department in step with the
// account. The member row is what tenant-scoped department queries read.
func (r *AuthRepository) syncMemberDepartment(ctx context.Context, q *sqlcstore.Queries, userID uint64, departmentID *uint64) error {
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	if tenantID == 0 {
		return nil
	}
	err := q.UpdateTenantMemberDepartment(ctx, sqlcstore.UpdateTenantMemberDepartmentParams{
		TenantID: tenantID, UserID: userID, DepartmentID: ptrUint64Null(departmentID),
		Actor: actorID(ctx),
	})
	return err
}

// UpdateUserStatus enables or disables an account and revokes its refresh tokens when disabling.
func (r *AuthRepository) UpdateUserStatus(ctx context.Context, userID uint64, enabled bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if err := r.requireTenantMember(ctx, q, userID); err != nil {
		return err
	}
	if !enabled {
		tenantID, _ := ctxkey.TenantIDFrom(ctx)
		if err := guardLastTenantAdmin(ctx, tx, tenantID, userID); err != nil {
			return err
		}
	}
	affected, err := q.UpdateUserStatus(ctx, sqlcstore.UpdateUserStatusParams{
		Enabled: enabled, ID: int64(userID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrUserProtected
	}
	if !enabled {
		if err := q.RevokeAllUserRefreshTokens(ctx, sqlcstore.RevokeAllUserRefreshTokensParams{
			RevokeReason: "user disabled", UserID: userID,
		}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteUser soft deletes a global account. It is a platform operation: the
// caller must have already removed every tenant membership (active or
// disabled), otherwise the account is still bound and the delete is refused.
//
// sys_user is shared by every tenant, so this must never run inside a tenant
// transaction: sys_tenant_member is RLS-protected and the membership count
// would only see the current tenant. The platform identity plus RLS bypass
// makes the count authoritative across tenants.
//
// Locking the account row with FOR UPDATE serialises against a concurrent
// membership insert, whose app_guard_deleted_user_membership trigger reads the
// same row FOR SHARE.
func (r *AuthRepository) DeleteUser(ctx context.Context, userID uint64) error {
	db := r.platformHandle()
	if db == nil {
		return ErrNotFound
	}
	ctx = ctxkey.WithRLSBypass(ctxkey.WithoutTx(ctx), true)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	user, err := q.LockUserForDelete(ctx, int64(userID))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if user.DeletedAt.Valid {
		return ErrNotFound
	}
	if user.IsSuperAdmin {
		return ErrUserProtected
	}
	remaining, err := q.CountMembershipsForUser(ctx, userID)
	if err != nil {
		return err
	}
	if remaining > 0 {
		return ErrUserHasMemberships
	}
	affected, err := q.SoftDeleteUser(ctx, sqlcstore.SoftDeleteUserParams{
		ID: int64(userID), UpdatedBy: actorID(ctx),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrUserProtected
	}
	// The account is gone everywhere, so every remaining session must go too.
	if err := q.RevokeAllUserRefreshTokens(ctx, sqlcstore.RevokeAllUserRefreshTokensParams{
		RevokeReason: "user deleted", UserID: userID,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetUserPassword sets a new hash and revokes every refresh token of the user.
// mustChangePassword decides whether the user must change it on next login.
func (r *AuthRepository) ResetUserPassword(ctx context.Context, userID uint64, passwordHash string, mustChangePassword bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if err := r.requireTenantMember(ctx, q, userID); err != nil {
		return err
	}
	affected, err := q.ResetUserPassword(ctx, sqlcstore.ResetUserPasswordParams{
		PasswordHash: passwordHash, MustChangePassword: mustChangePassword, ID: int64(userID),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrUserProtected
	}
	if err := q.RevokeAllUserRefreshTokens(ctx, sqlcstore.RevokeAllUserRefreshTokensParams{
		RevokeReason: "password reset", UserID: userID,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// ForceLogoutUser bumps token_version and revokes refresh tokens, so both the access and the refresh token of every device stop working.
func (r *AuthRepository) ForceLogoutUser(ctx context.Context, userID uint64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if err := r.requireTenantMember(ctx, q, userID); err != nil {
		return err
	}
	if err := q.BumpUserTokenVersion(ctx, int64(userID)); err != nil {
		return err
	}
	if err := q.RevokeAllUserRefreshTokens(ctx, sqlcstore.RevokeAllUserRefreshTokensParams{
		RevokeReason: "forced logout", UserID: userID,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceUserRelations(ctx context.Context, tx *Tx, q *sqlcstore.Queries, userID uint64, roleIDs, positionIDs []uint64, addedOnly bool) error {
	actor := actorID(ctx)
	if err := assertRelationsBelongToTenant(ctx, tx, roleIDs, positionIDs); err != nil {
		return err
	}
	// Status validation is diff-based: on update, a reference the account
	// already holds may stay even if it was disabled since — only references
	// the write ADDS must be enabled. The old set is read from the database
	// inside this transaction, never trusted from the client payload.
	if addedOnly {
		oldRoleIDs, err := q.ListUserRoleIDs(ctx, userID)
		if err != nil {
			return err
		}
		oldPositionIDs, err := q.ListUserPositionIDs(ctx, userID)
		if err != nil {
			return err
		}
		if err := assertRefsEnabledDiff(ctx, tx, roleIDs, oldRoleIDs, positionIDs, oldPositionIDs); err != nil {
			return err
		}
	} else {
		if err := assertRefsEnabled(ctx, tx, roleIDs, positionIDs); err != nil {
			return err
		}
	}
	if err := q.DeleteUserRoles(ctx, userID); err != nil {
		return err
	}
	if err := q.DeleteUserPositions(ctx, userID); err != nil {
		return err
	}
	for _, roleID := range distinctIDs(roleIDs) {
		if err := q.InsertUserRole(ctx, sqlcstore.InsertUserRoleParams{
			UserID: userID, RoleID: roleID, CreatedBy: actor,
		}); err != nil {
			return fmt.Errorf("assign role %d: %w", roleID, err)
		}
	}
	for _, positionID := range distinctIDs(positionIDs) {
		if err := q.InsertUserPosition(ctx, sqlcstore.InsertUserPositionParams{
			UserID: userID, PositionID: positionID, CreatedBy: actor,
		}); err != nil {
			return fmt.Errorf("assign position %d: %w", positionID, err)
		}
	}
	return nil
}

// addedIDs returns the distinct ids in newIDs that are not in oldIDs — the set
// a diff-based status validation must check.
func addedIDs(newIDs, oldIDs []uint64) []uint64 {
	old := make(map[uint64]struct{}, len(oldIDs))
	for _, id := range oldIDs {
		old[id] = struct{}{}
	}
	seen := make(map[uint64]struct{}, len(newIDs))
	added := make([]uint64, 0, len(newIDs))
	for _, id := range newIDs {
		if id == 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if _, exists := old[id]; !exists {
			added = append(added, id)
		}
	}
	return added
}

// columnEnabled reports whether one row is enabled by id, or sql.ErrNoRows.
func columnEnabled(ctx context.Context, tx *Tx, table string, id uint64) (bool, error) {
	var enabled bool
	err := tx.QueryRowContext(ctx,
		fmt.Sprintf(sqlQuery("ColumnEnabledSelect"), table), int64(id)).Scan(&enabled)
	return enabled, err
}

// assertRefsEnabledDiff refuses references a write ADDS when they are
// disabled; references the account already holds pass untouched. This is the
// "modify keeps existing, added must be enabled" half of the shared status
// convention.
func assertRefsEnabledDiff(ctx context.Context, tx *Tx, roleIDs, oldRoleIDs, positionIDs, oldPositionIDs []uint64) error {
	for _, id := range addedIDs(roleIDs, oldRoleIDs) {
		enabled, err := columnEnabled(ctx, tx, "sys_role", id)
		if errors.Is(err, sql.ErrNoRows) {
			continue // the insert below reports the missing role
		}
		if err != nil {
			return err
		}
		if !enabled {
			return fmt.Errorf("%w: role %d", ErrRoleDisabled, id)
		}
	}
	for _, id := range addedIDs(positionIDs, oldPositionIDs) {
		enabled, err := columnEnabled(ctx, tx, "sys_position", id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if !enabled {
			return fmt.Errorf("%w: position %d", ErrPositionDisabled, id)
		}
	}
	return nil
}

// assertRefsEnabled refuses ANY disabled reference; used on create, where
// every association is new.
func assertRefsEnabled(ctx context.Context, tx *Tx, roleIDs, positionIDs []uint64) error {
	return assertRefsEnabledDiff(ctx, tx, roleIDs, nil, positionIDs, nil)
}

// assertDepartmentEnabled refuses a NEW department association pointing at a
// missing, out-of-tenant, or disabled department.
func assertDepartmentEnabled(ctx context.Context, tx *Tx, departmentID uint64) error {
	enabled, err := columnEnabled(ctx, tx, "sys_department", departmentID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRelationOutOfTenant
	}
	if err != nil {
		return err
	}
	if !enabled {
		return ErrDepartmentDisabled
	}
	return nil
}

// assertDepartmentsEnabledDiff refuses departments a write ADDS when they are
// disabled; ids already held (preserved) pass untouched.
func assertDepartmentsEnabledDiff(ctx context.Context, tx *Tx, departmentIDs, preserved []uint64) error {
	for _, id := range addedIDs(departmentIDs, preserved) {
		if err := assertDepartmentEnabled(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// memberRoleIDs lists the role ids a member of one tenant currently holds.
func memberRoleIDs(ctx context.Context, tx *Tx, tenantID, userID uint64) ([]uint64, error) {
	rows, err := tx.QueryContext(ctx, sqlQuery("memberRoleIDsSelectSysUserRole"), tenantID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []uint64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, uint64(id))
	}
	return ids, rows.Err()
}

// memberPositionIDs lists the position ids a member of one tenant currently holds.
func memberPositionIDs(ctx context.Context, tx *Tx, tenantID, userID uint64) ([]uint64, error) {
	rows, err := tx.QueryContext(ctx, sqlQuery("memberPositionIDsSelectSysUserPosition"), tenantID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []uint64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, uint64(id))
	}
	return ids, rows.Err()
}

// int64SliceToUint64 converts a wire id list for the diff helpers.
func int64SliceToUint64(values []int64) []uint64 {
	out := make([]uint64, 0, len(values))
	for _, value := range values {
		if value > 0 {
			out = append(out, uint64(value))
		}
	}
	return out
}

func distinctIDs(values []uint64) []uint64 {
	seen := make(map[uint64]struct{}, len(values))
	result := make([]uint64, 0, len(values))
	for _, value := range values {
		if value == 0 {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

// assertRelationsBelongToTenant refuses role/position ids owned by another
// tenant. sys_user_role and sys_user_position carry the tenant of the
// *assignment*, while the id they point at lives in a per-tenant table whose
// foreign key only checks existence. The policy loader keys on
// (roleID, tenantID), so a foreign grant never activates — but the row still
// pollutes role usage counts and the "assigned users" lists, and it is a
// cross-tenant reference the tenant boundary is supposed to forbid.
func assertRelationsBelongToTenant(ctx context.Context, tx *Tx, roleIDs, positionIDs []uint64) error {
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	if tenantID == 0 {
		return nil
	}
	tables := []struct {
		name string
		ids  []uint64
	}{
		{"sys_role", roleIDs},
		{"sys_position", positionIDs},
	}
	for _, table := range tables {
		ids := distinctIDs(table.ids)
		if len(ids) == 0 {
			continue
		}
		// table.name is a package constant; the ids and tenant are bound.
		query := "SELECT COUNT(*) FROM " + table.name +
			" WHERE id = ANY($1) AND tenant_id = $2 AND deleted_at IS NULL"
		var found int
		if err := tx.QueryRowContext(ctx, query, int64Slice(ids), tenantID).Scan(&found); err != nil {
			return err
		}
		if found != len(ids) {
			return ErrRelationOutOfTenant
		}
	}
	return nil
}

func int64Slice(values []uint64) []int64 {
	out := make([]int64, 0, len(values))
	for _, value := range values {
		out = append(out, int64(value))
	}
	return out
}

func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize
}
