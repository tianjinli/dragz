package member

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/sqlc-dev/pqtype"
	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

var (
	ErrNotFound             = errors.New("member: not found")
	ErrLevelNotFound        = errors.New("member: level not found")
	ErrDuplicate            = errors.New("member: duplicate")
	ErrLevelCodeExists      = errors.New("member: level code already exists")
	ErrLevelGrowthExists    = errors.New("member: level min growth already exists")
	ErrLevelDefaultConflict = errors.New("member: default level already exists")
	ErrLevelInUse           = errors.New("member: level still has members")
	ErrInsufficientPoints   = errors.New("member: insufficient points")
	ErrMobileTaken          = errors.New("member: mobile already bound")
	ErrEmailTaken           = errors.New("member: email already bound")
	ErrTenantRequired       = errors.New("member: tenant is required")
	ErrDefaultLevelMissing  = errors.New("member: no enabled default level")
	ErrLevelDisabled        = errors.New("member: level is disabled")
	ErrFieldsInvalid        = errors.New("member: invalid fields")
	ErrMemberInUse          = errors.New("member: account still has tenant memberships")
	ErrLastLoginMethod      = errors.New("member: last login method cannot be removed")
)

// Repository wraps the sqlc-generated queries for the member plugin. Request
// paths pass ctx.DB (which honors the request transaction through
// store.Queries); event handlers pass ctx.PlatformDB with an explicit tenant.
type Repository struct {
	app *app.Context
	db  *store.DB
}

func NewRepository(appCtx *app.Context, db *store.DB) *Repository {
	return &Repository{app: appCtx, db: db}
}

func (r *Repository) q(ctx context.Context) *sqlcstore.Queries {
	return store.Queries(ctx, r.db)
}

// platformTx opens a BYPASSRLS transaction pinned to one tenant. Eventbus
// subscribers have no request tenant, so the tenant always comes from the
// event payload and explicit SQL filters.
func (r *Repository) platformTx(ctx context.Context, tenantID uint64) (context.Context, *store.Tx, error) {
	if tenantID == 0 {
		return nil, nil, ErrTenantRequired
	}
	bg := ctxkey.WithRLSBypass(ctxkey.WithTenantID(context.Background(), tenantID), true)
	tx, err := r.app.PlatformDB.BeginTx(bg, nil)
	if err != nil {
		return nil, nil, err
	}
	// Carry the transaction on the context so repository queries bound to
	// ctxDBTX use this tenant session instead of an unscoped pool connection.
	return ctxkey.WithTx(bg, tx.Tx), tx, nil
}

// platformAllTx opens a BYPASSRLS transaction on the platform handle without a
// tenant. Platform console requests are authenticated without a tenant, so the
// request transaction (tenant 0, RLS bypass off) cannot read tenant-scoped rows
// such as member_tenant_member or sys_tenant; account management that
// aggregates across tenants must run here instead.
func (r *Repository) platformAllTx(ctx context.Context) (context.Context, *store.Tx, error) {
	if r.app == nil || r.app.PlatformDB == nil {
		return nil, nil, errors.New("member: platform database is not configured")
	}
	bg := ctxkey.WithRLSBypass(ctxkey.WithTenantID(ctxkey.WithoutTx(ctx), 0), true)
	tx, err := r.app.PlatformDB.BeginTx(bg, nil)
	if err != nil {
		return nil, nil, err
	}
	return ctxkey.WithTx(bg, tx.Tx), tx, nil
}

// platformRead runs fn inside a read-only platform transaction (committed on
// success, rolled back on error) so cross-tenant reads see every tenant.
func (r *Repository) platformRead(ctx context.Context, fn func(context.Context) error) error {
	qctx, tx, err := r.platformAllTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(qctx); err != nil {
		return err
	}
	return tx.Commit()
}

// ---------------------------------------------------------------------------
// DTOs
// ---------------------------------------------------------------------------

type MemberItem struct {
	ID              uint64     `json:"id"` // member_user_id
	TenantID        uint64     `json:"tenantId"`
	Nickname        string     `json:"nickname"`
	Mobile          string     `json:"mobile"`
	Email           string     `json:"email"`
	AvatarFileID    uint64     `json:"avatarFileId,omitempty"`
	SocialProviders []string   `json:"socialProviders"`
	UserEnabled     bool       `json:"userEnabled"`
	RegisteredAt    time.Time  `json:"registeredAt"`
	LevelID         uint64     `json:"levelId"`
	LevelName       string     `json:"levelName"`
	LevelCode       string     `json:"levelCode"`
	DiscountRate    string     `json:"discountRate"`
	PointsRate      string     `json:"pointsRate"`
	Growth          int64      `json:"growth"`
	Points          int64      `json:"points"`
	Source          string     `json:"source"`
	SourceChannel   string     `json:"sourceChannel"`
	Enabled         bool       `json:"enabled"`
	JoinedAt        time.Time  `json:"joinedAt"`
	LastActiveAt    *time.Time `json:"lastActiveAt,omitempty"`
	Remark          string     `json:"remark"`
}

type LevelItem struct {
	ID           uint64          `json:"id"`
	Code         string          `json:"code"`
	Name         string          `json:"name"`
	MinGrowth    int64           `json:"minGrowth"`
	DiscountRate string          `json:"discountRate"`
	PointsRate   string          `json:"pointsRate"`
	Benefits     json.RawMessage `json:"benefits"`
	IsDefault    bool            `json:"isDefault"`
	Enabled      bool            `json:"enabled"`
	Remark       string          `json:"remark"`
}

type LedgerItem struct {
	ID           uint64    `json:"id"`
	MemberUserID uint64    `json:"memberUserId"`
	BizType      string    `json:"bizType"`
	BizNo        string    `json:"bizNo"`
	PointsDelta  int64     `json:"pointsDelta"`
	GrowthDelta  int64     `json:"growthDelta"`
	PointsAfter  int64     `json:"pointsAfter"`
	GrowthAfter  int64     `json:"growthAfter"`
	LevelIDAfter uint64    `json:"levelIdAfter,omitempty"`
	Remark       string    `json:"remark"`
	OperatorID   uint64    `json:"operatorId"`
	CreatedAt    time.Time `json:"createdAt"`
}

type MemberFilter struct {
	Keyword       string
	LevelID       uint64
	Enabled       *bool
	Source        string
	SourceChannel string
	UnboundMobile *bool
	JoinedFrom    *time.Time
	JoinedTo      *time.Time
	Page          int
	PageSize      int
}

type SaveLevelInput struct {
	Code         string
	Name         string
	MinGrowth    int64
	DiscountRate string
	PointsRate   string
	Benefits     json.RawMessage
	IsDefault    bool
	Enabled      bool
	Remark       string
}

// MemberSocialBinding is one third-party login binding of a member account
// (core sys_social_user rows with user_type='member'). The shape matches the
// admin console's binding payload so both consoles render identically.
type MemberSocialBinding struct {
	ID               uint64     `json:"id"`
	ProviderID       uint64     `json:"providerId"`
	ProviderType     string     `json:"providerType"`
	ProviderName     string     `json:"providerName"`
	ExternalUserID   string     `json:"externalUserId"`
	ExternalUsername string     `json:"externalUsername"`
	ExternalEmail    string     `json:"externalEmail"`
	BoundAt          time.Time  `json:"boundAt"`
	LastLoginAt      *time.Time `json:"lastLoginAt"`
}

// MemberAccountItem is one row of the platform console's global member account
// list. MembershipCount and SocialBindings are aggregated across tenants.
type MemberAccountItem struct {
	ID              uint64                `json:"id"`
	Nickname        string                `json:"nickname"`
	Mobile          string                `json:"mobile"`
	Email           string                `json:"email"`
	Gender          int16                 `json:"gender"`
	AvatarFileID    uint64                `json:"avatarFileId,omitempty"`
	Enabled         bool                  `json:"enabled"`
	RegisteredAt    time.Time             `json:"registeredAt"`
	LastLoginAt     *time.Time            `json:"lastLoginAt,omitempty"`
	Remark          string                `json:"remark"`
	MembershipCount uint64                `json:"membershipCount"`
	SocialBindings  []MemberSocialBinding `json:"socialBindings"`
}

// MemberAccountMembership is one tenant relationship of a global member
// account, shown in the account detail drawer.
type MemberAccountMembership struct {
	TenantID      uint64     `json:"tenantId"`
	TenantCode    string     `json:"tenantCode"`
	TenantName    string     `json:"tenantName"`
	TenantEnabled bool       `json:"tenantEnabled"`
	TenantLive    bool       `json:"tenantLive"`
	LevelID       uint64     `json:"levelId"`
	LevelName     string     `json:"levelName"`
	LevelCode     string     `json:"levelCode"`
	Points        int64      `json:"points"`
	Growth        int64      `json:"growth"`
	Source        string     `json:"source"`
	Enabled       bool       `json:"enabled"`
	JoinedAt      time.Time  `json:"joinedAt"`
	LastActiveAt  *time.Time `json:"lastActiveAt,omitempty"`
	Remark        string     `json:"remark"`
}

// MemberAccountDetail is the platform console view of one global member
// account: the account row plus every live tenant relationship.
type MemberAccountDetail struct {
	MemberAccountItem
	Birthday    string                    `json:"birthday,omitempty"`
	Memberships []MemberAccountMembership `json:"memberships"`
}

// MemberAccountFilter filters the platform console's global member list.
type MemberAccountFilter struct {
	Keyword        string
	Enabled        *bool
	SocialBound    *bool
	SocialProvider string
	RegisteredFrom *time.Time
	RegisteredTo   *time.Time
	Page           int
	PageSize       int
}

// SaveMemberAccountInput carries the profile fields the platform console can
// set on a global member account.
type SaveMemberAccountInput struct {
	Nickname string
	Mobile   string
	Email    string
	Gender   int16
	Remark   string
	Enabled  bool
}

// UpdateMemberAccountInput is the edit-drawer payload: profile fields plus an
// optional enabled flag. A non-empty Mobile different from the stored one is
// rebound through the same uniqueness rule as BindMemberMobile.
type UpdateMemberAccountInput struct {
	Nickname string
	Mobile   string
	Email    string
	Gender   int16
	Remark   string
	Enabled  *bool
}

// ---------------------------------------------------------------------------
// Global member_user
// ---------------------------------------------------------------------------

func (r *Repository) GetMemberUser(ctx context.Context, id uint64) (sqlcstore.MemberUser, error) {
	return r.q(ctx).GetMemberUserByID(ctx, int64(id))
}

func (r *Repository) GetMemberUserByMobile(ctx context.Context, mobile string) (sqlcstore.MemberUser, error) {
	return r.q(ctx).GetMemberUserByMobile(ctx, normalizeMobile(mobile))
}

func (r *Repository) GetMemberUserByEmail(ctx context.Context, email string) (sqlcstore.MemberUser, error) {
	return r.q(ctx).GetMemberUserByEmail(ctx, strings.TrimSpace(email))
}

func (r *Repository) CreateMemberUser(ctx context.Context, mobile, nickname string, avatarFileID uint64) (uint64, error) {
	var avatar sql.NullInt64
	if avatarFileID > 0 {
		avatar = sql.NullInt64{Int64: int64(avatarFileID), Valid: true}
	}
	id, err := r.q(ctx).CreateMemberUser(ctx, sqlcstore.CreateMemberUserParams{
		Mobile: mobile, Nickname: nickname, AvatarFileID: avatar,
	})
	return uint64(id), mapMemberErr(err)
}

func (r *Repository) UpdateMemberUserMobile(ctx context.Context, id uint64, mobile string, operatorID uint64) error {
	affected, err := r.q(ctx).UpdateMemberUserMobile(ctx, sqlcstore.UpdateMemberUserMobileParams{
		Mobile: normalizeMobile(mobile), UpdatedBy: operatorID, ID: int64(id),
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) UpdateMemberUserGlobal(ctx context.Context, id uint64, enabled bool, nickname string, avatarFileID, operatorID uint64) error {
	var avatar sql.NullInt64
	if avatarFileID > 0 {
		avatar = sql.NullInt64{Int64: int64(avatarFileID), Valid: true}
	}
	affected, err := r.q(ctx).UpdateMemberUserGlobal(ctx, sqlcstore.UpdateMemberUserGlobalParams{
		Enabled: enabled, Nickname: nickname, AvatarFileID: avatar,
		UpdatedBy: operatorID, ID: int64(id),
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) SoftDeleteMemberUser(ctx context.Context, id, operatorID uint64) error {
	affected, err := r.q(ctx).SoftDeleteMemberUser(ctx, sqlcstore.SoftDeleteMemberUserParams{
		ID: int64(id), UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// SetAccountEnabled toggles the global account status. Disabling the account
// stops the member from signing in everywhere; tenant memberships stay intact.
func (r *Repository) SetAccountEnabled(ctx context.Context, id uint64, enabled bool, operatorID uint64) error {
	affected, err := r.q(ctx).SetMemberUserEnabled(ctx, sqlcstore.SetMemberUserEnabledParams{
		Enabled: enabled, UpdatedBy: operatorID, ID: int64(id),
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// Platform console: global member account management
// ---------------------------------------------------------------------------

// ListAccounts lists every global member account with its cross-tenant
// membership count and social bindings. It runs on the platform handle with
// RLS bypass so the aggregates see every tenant.
func (r *Repository) ListAccounts(ctx context.Context, filter MemberAccountFilter) ([]MemberAccountItem, int64, error) {
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize < 1 {
		filter.PageSize = 20
	}
	if filter.PageSize > 100 {
		filter.PageSize = 100
	}
	params := sqlcstore.ListMemberAccountsParams{
		Limit: int32(filter.PageSize), Offset: int32((filter.Page - 1) * filter.PageSize),
	}
	countParams := sqlcstore.CountMemberAccountsParams{}
	pattern, memberID := memberKeyword(filter.Keyword)
	if pattern.Valid {
		params.KeywordPattern = pattern
		countParams.KeywordPattern = pattern
	}
	if memberID.Valid {
		params.MemberID = memberID
		countParams.MemberID = memberID
	}
	if filter.Enabled != nil {
		value := sql.NullBool{Bool: *filter.Enabled, Valid: true}
		params.Enabled = value
		countParams.Enabled = value
	}
	if filter.SocialBound != nil {
		value := sql.NullBool{Bool: *filter.SocialBound, Valid: true}
		params.SocialBound = value
		countParams.SocialBound = value
	}
	if provider := strings.TrimSpace(filter.SocialProvider); provider != "" {
		value := sql.NullString{String: provider, Valid: true}
		params.SocialProvider = value
		countParams.SocialProvider = value
	}
	if filter.RegisteredFrom != nil {
		value := sql.NullTime{Time: *filter.RegisteredFrom, Valid: true}
		params.RegisteredFrom = value
		countParams.RegisteredFrom = value
	}
	if filter.RegisteredTo != nil {
		value := sql.NullTime{Time: *filter.RegisteredTo, Valid: true}
		params.RegisteredTo = value
		countParams.RegisteredTo = value
	}
	items := make([]MemberAccountItem, 0)
	var total int64
	err := r.platformRead(ctx, func(qctx context.Context) error {
		q := r.q(qctx)
		rows, err := q.ListMemberAccounts(qctx, params)
		if err != nil {
			return mapMemberErr(err)
		}
		total, err = q.CountMemberAccounts(qctx, countParams)
		if err != nil {
			return mapMemberErr(err)
		}
		for _, row := range rows {
			items = append(items, mapAccountItem(row))
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GetAccountDetail returns one global member account together with every live
// tenant membership and social binding.
func (r *Repository) GetAccountDetail(ctx context.Context, id uint64) (MemberAccountDetail, error) {
	var detail MemberAccountDetail
	err := r.platformRead(ctx, func(qctx context.Context) error {
		q := r.q(qctx)
		user, err := q.GetMemberUserByID(qctx, int64(id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return mapMemberErr(err)
		}
		memberships, err := q.ListMemberAccountMemberships(qctx, id)
		if err != nil {
			return mapMemberErr(err)
		}
		bindings, err := q.ListMemberAccountBindings(qctx, id)
		if err != nil {
			return mapMemberErr(err)
		}
		detail = MemberAccountDetail{
			MemberAccountItem: MemberAccountItem{
				ID: uint64(user.ID), Nickname: user.Nickname, Mobile: user.Mobile,
				Email: user.Email, Gender: user.Gender, Enabled: user.Enabled,
				RegisteredAt: user.RegisteredAt, LastLoginAt: nullTimePtr(user.LastLoginAt),
				Remark: user.Remark, MembershipCount: uint64(len(memberships)),
				SocialBindings: mapAccountBindings(bindings),
			},
			Memberships: mapAccountMemberships(memberships),
		}
		if user.AvatarFileID.Valid {
			detail.AvatarFileID = uint64(user.AvatarFileID.Int64)
		}
		if user.Birthday.Valid {
			detail.Birthday = user.Birthday.Time.Format("2006-01-02")
		}
		return nil
	})
	if err != nil {
		return MemberAccountDetail{}, err
	}
	return detail, nil
}

// CreateAccount creates a global member account from the platform console. It
// runs in the request transaction: member_user is global (no RLS). A duplicate
// mobile or email is checked up front so the conflict never aborts the request
// transaction (a 4xx response still commits it).
func (r *Repository) CreateAccount(ctx context.Context, in SaveMemberAccountInput, operatorID uint64) (uint64, error) {
	in.Mobile = normalizeMobile(in.Mobile)
	if in.Mobile != "" {
		if _, err := r.q(ctx).GetMemberUserByMobile(ctx, in.Mobile); err == nil {
			return 0, ErrMobileTaken
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, mapMemberErr(err)
		}
	}
	if in.Email = strings.TrimSpace(in.Email); in.Email != "" {
		if _, err := r.q(ctx).GetMemberUserByEmail(ctx, in.Email); err == nil {
			return 0, ErrEmailTaken
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, mapMemberErr(err)
		}
	}
	id, err := r.q(ctx).CreateMemberAccount(ctx, sqlcstore.CreateMemberAccountParams{
		Mobile: in.Mobile, Nickname: in.Nickname, Email: in.Email, Gender: in.Gender,
		Remark: in.Remark, Enabled: in.Enabled, CreatedBy: operatorID,
	})
	if err != nil {
		return 0, mapMemberErr(err)
	}
	return uint64(id), nil
}

// UpdateAccountProfile updates the editable profile fields of a global account.
func (r *Repository) UpdateAccountProfile(ctx context.Context, id uint64, in SaveMemberAccountInput, operatorID uint64) error {
	affected, err := r.q(ctx).UpdateMemberAccountProfile(ctx, sqlcstore.UpdateMemberAccountProfileParams{
		Nickname: in.Nickname, Email: in.Email, Gender: in.Gender, Remark: in.Remark,
		UpdatedBy: operatorID, ID: int64(id),
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteAccount soft deletes a global member account. It locks the account row
// and refuses while any live tenant membership exists, so a tenant never loses
// a member behind its back. The whole check-and-delete runs in one platform
// transaction with RLS bypass because the membership count spans tenants.
func (r *Repository) DeleteAccount(ctx context.Context, id, operatorID uint64) error {
	qctx, tx, err := r.platformAllTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.q(qctx)
	locked, err := q.LockMemberUserForDelete(qctx, int64(id))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return mapMemberErr(err)
	}
	if locked.DeletedAt.Valid {
		return ErrNotFound
	}
	links, err := q.CountMemberAccountActiveLinks(qctx, id)
	if err != nil {
		return mapMemberErr(err)
	}
	if links > 0 {
		return ErrMemberInUse
	}
	if err := q.DeleteMemberIdentitiesByUser(qctx, id); err != nil {
		return mapMemberErr(err)
	}
	affected, err := q.SoftDeleteMemberUser(qctx, sqlcstore.SoftDeleteMemberUserParams{
		ID: int64(id), UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// UnbindAccountIdentity removes one social binding from a global member
// account. The binding must belong to the account, and an account without a
// mobile keeps its last binding as the only way back in.
func (r *Repository) UnbindAccountIdentity(ctx context.Context, accountID, bindingID uint64) (sqlcstore.GetMemberIdentityByIDRow, error) {
	identity, err := r.GetMemberIdentity(ctx, bindingID)
	if errors.Is(err, sql.ErrNoRows) {
		return identity, ErrNotFound
	}
	if err != nil {
		return identity, mapMemberErr(err)
	}
	if identity.UserID != accountID {
		return identity, ErrNotFound
	}
	user, err := r.GetMemberUser(ctx, accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return identity, ErrNotFound
	}
	if err != nil {
		return identity, mapMemberErr(err)
	}
	count, err := r.CountMemberIdentities(ctx, accountID)
	if err != nil {
		return identity, mapMemberErr(err)
	}
	if user.Mobile == "" && count <= 1 {
		return identity, ErrLastLoginMethod
	}
	if err := r.DeleteMemberIdentity(ctx, bindingID); err != nil {
		return identity, err
	}
	return identity, nil
}

func nullTimePtr(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	stamp := value.Time
	return &stamp
}

func parseAccountBindings(raw string) []MemberSocialBinding {
	bindings := []MemberSocialBinding{}
	if raw == "" {
		return bindings
	}
	if json.Unmarshal([]byte(raw), &bindings) != nil || bindings == nil {
		return []MemberSocialBinding{}
	}
	return bindings
}

func mapAccountItem(row sqlcstore.ListMemberAccountsRow) MemberAccountItem {
	item := MemberAccountItem{
		ID: uint64(row.ID), Nickname: row.Nickname, Mobile: row.Mobile, Email: row.Email,
		Gender: row.Gender, Enabled: row.Enabled, RegisteredAt: row.RegisteredAt,
		LastLoginAt: nullTimePtr(row.LastLoginAt), Remark: row.Remark,
		MembershipCount: row.MembershipCount,
		SocialBindings:  parseAccountBindings(row.SocialBindings),
	}
	if row.AvatarFileID.Valid {
		item.AvatarFileID = uint64(row.AvatarFileID.Int64)
	}
	return item
}

func mapAccountBindings(rows []sqlcstore.ListMemberAccountBindingsRow) []MemberSocialBinding {
	bindings := make([]MemberSocialBinding, 0, len(rows))
	for _, row := range rows {
		bindings = append(bindings, MemberSocialBinding{
			ID: uint64(row.ID), ProviderID: row.ProviderID,
			ProviderType: row.ProviderType, ProviderName: row.ProviderName,
			ExternalUserID: row.ExternalUserID, ExternalUsername: row.ExternalUsername,
			ExternalEmail: row.ExternalEmail, BoundAt: row.BoundAt,
			LastLoginAt: nullTimePtr(row.LastLoginAt),
		})
	}
	return bindings
}

func mapAccountMemberships(rows []sqlcstore.ListMemberAccountMembershipsRow) []MemberAccountMembership {
	memberships := make([]MemberAccountMembership, 0, len(rows))
	for _, row := range rows {
		memberships = append(memberships, MemberAccountMembership{
			TenantID: row.TenantID, TenantCode: row.TenantCode, TenantName: row.TenantName,
			TenantEnabled: row.TenantEnabled, TenantLive: row.TenantLive.Bool,
			LevelID: row.LevelID, LevelName: row.LevelName, LevelCode: row.LevelCode,
			Points: row.Points, Growth: row.Growth, Source: row.Source,
			Enabled: row.Enabled, JoinedAt: row.JoinedAt,
			LastActiveAt: nullTimePtr(row.LastActiveAt), Remark: row.Remark,
		})
	}
	return memberships
}

// ---------------------------------------------------------------------------
// Tenant membership
// ---------------------------------------------------------------------------

func (r *Repository) GetMemberTenantLink(ctx context.Context, tenantID, memberUserID uint64) (sqlcstore.MemberTenantMember, error) {
	return r.q(ctx).GetMemberTenantLink(ctx, sqlcstore.GetMemberTenantLinkParams{
		TenantID: tenantID, MemberUserID: memberUserID,
	})
}

func (r *Repository) GetMemberTenantLinkForUpdate(ctx context.Context, tenantID, memberUserID uint64) (sqlcstore.MemberTenantMember, error) {
	return r.q(ctx).GetMemberTenantLinkForUpdate(ctx, sqlcstore.GetMemberTenantLinkForUpdateParams{
		TenantID: tenantID, MemberUserID: memberUserID,
	})
}

func (r *Repository) InsertMemberTenantLink(ctx context.Context, tenantID, memberUserID, levelID uint64, source, remark string, operatorID uint64) error {
	affected, err := r.q(ctx).InsertMemberTenantLink(ctx, sqlcstore.InsertMemberTenantLinkParams{
		TenantID: tenantID, MemberUserID: memberUserID, LevelID: levelID,
		Source: source, Remark: remark, CreatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrDuplicate
	}
	return nil
}

func (r *Repository) ReviveMemberTenantLink(ctx context.Context, tenantID, memberUserID, levelID uint64, source string, operatorID uint64) error {
	affected, err := r.q(ctx).ReviveMemberTenantLink(ctx, sqlcstore.ReviveMemberTenantLinkParams{
		TenantID: tenantID, MemberUserID: memberUserID, LevelID: levelID,
		Source: source, UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) UpdateMemberTenantLink(ctx context.Context, tenantID, memberUserID, levelID uint64, remark string, operatorID uint64) error {
	affected, err := r.q(ctx).UpdateMemberTenantLink(ctx, sqlcstore.UpdateMemberTenantLinkParams{
		TenantID: tenantID, MemberUserID: memberUserID, LevelID: levelID,
		Remark: remark, UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) SetMemberTenantEnabled(ctx context.Context, tenantID, memberUserID uint64, enabled bool, operatorID uint64) error {
	affected, err := r.q(ctx).SetMemberTenantEnabled(ctx, sqlcstore.SetMemberTenantEnabledParams{
		TenantID: tenantID, MemberUserID: memberUserID, Enabled: enabled, UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) SoftDeleteMemberTenantLink(ctx context.Context, tenantID, memberUserID, operatorID uint64) error {
	affected, err := r.q(ctx).SoftDeleteMemberTenantLink(ctx, sqlcstore.SoftDeleteMemberTenantLinkParams{
		TenantID: tenantID, MemberUserID: memberUserID, UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) UpdateMemberBalances(ctx context.Context, tenantID, memberUserID uint64, points, growth int64, levelID uint64) error {
	return mapMemberErr(r.q(ctx).UpdateMemberBalances(ctx, sqlcstore.UpdateMemberBalancesParams{
		TenantID: tenantID, MemberUserID: memberUserID,
		Points: points, Growth: growth, LevelID: levelID,
	}))
}

func (r *Repository) ListMembers(ctx context.Context, tenantID uint64, filter MemberFilter) ([]MemberItem, int64, error) {
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize < 1 {
		filter.PageSize = 20
	}
	if filter.PageSize > 100 {
		filter.PageSize = 100
	}
	params := sqlcstore.ListMemberTenantLinksParams{
		TenantID: tenantID,
		Limit:    int32(filter.PageSize),
		Offset:   int32((filter.Page - 1) * filter.PageSize),
	}
	params.KeywordPattern, params.MemberID = memberKeyword(filter.Keyword)
	if filter.LevelID > 0 {
		params.LevelID = sql.NullInt64{Int64: int64(filter.LevelID), Valid: true}
	}
	if filter.Enabled != nil {
		params.Enabled = sql.NullBool{Bool: *filter.Enabled, Valid: true}
	}
	if filter.Source != "" {
		params.Source = sql.NullString{String: filter.Source, Valid: true}
	}
	if filter.SourceChannel != "" {
		params.SourceChannel = sql.NullString{String: filter.SourceChannel, Valid: true}
	}
	if filter.UnboundMobile != nil {
		params.UnboundMobile = sql.NullBool{Bool: *filter.UnboundMobile, Valid: true}
	}
	if filter.JoinedFrom != nil {
		params.JoinedFrom = sql.NullTime{Time: *filter.JoinedFrom, Valid: true}
	}
	if filter.JoinedTo != nil {
		params.JoinedTo = sql.NullTime{Time: *filter.JoinedTo, Valid: true}
	}
	rows, err := r.q(ctx).ListMemberTenantLinks(ctx, params)
	if err != nil {
		return nil, 0, mapMemberErr(err)
	}
	countParams := sqlcstore.CountMemberTenantLinksParams{
		TenantID: tenantID, KeywordPattern: params.KeywordPattern, MemberID: params.MemberID,
		LevelID: params.LevelID, Enabled: params.Enabled, Source: params.Source,
		SourceChannel: params.SourceChannel,
		UnboundMobile: params.UnboundMobile, JoinedFrom: params.JoinedFrom, JoinedTo: params.JoinedTo,
	}
	total, err := r.q(ctx).CountMemberTenantLinks(ctx, countParams)
	if err != nil {
		return nil, 0, mapMemberErr(err)
	}
	items := make([]MemberItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, mapMemberItem(row))
	}
	return items, total, nil
}

func (r *Repository) GetMemberDetail(ctx context.Context, tenantID, memberUserID uint64) (MemberItem, error) {
	row, err := r.q(ctx).GetMemberDetail(ctx, sqlcstore.GetMemberDetailParams{
		TenantID: tenantID, MemberUserID: memberUserID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return MemberItem{}, ErrNotFound
	}
	if err != nil {
		return MemberItem{}, mapMemberErr(err)
	}
	return mapMemberItem(sqlcstore.ListMemberTenantLinksRow(row)), nil
}

// ---------------------------------------------------------------------------
// Levels
// ---------------------------------------------------------------------------

func (r *Repository) ListLevels(ctx context.Context, tenantID uint64) ([]LevelItem, error) {
	rows, err := r.q(ctx).ListMemberLevels(ctx, tenantID)
	if err != nil {
		return nil, mapMemberErr(err)
	}
	items := make([]LevelItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, mapLevelItem(row))
	}
	return items, nil
}

func (r *Repository) GetLevel(ctx context.Context, tenantID, levelID uint64) (sqlcstore.MemberLevel, error) {
	return r.q(ctx).GetMemberLevelByID(ctx, sqlcstore.GetMemberLevelByIDParams{
		TenantID: tenantID, ID: int64(levelID),
	})
}

func (r *Repository) GetDefaultLevel(ctx context.Context, tenantID uint64) (sqlcstore.MemberLevel, error) {
	row, err := r.q(ctx).GetDefaultMemberLevel(ctx, tenantID)
	if errors.Is(err, sql.ErrNoRows) {
		return sqlcstore.MemberLevel{}, ErrDefaultLevelMissing
	}
	return row, mapMemberErr(err)
}

func (r *Repository) GetQualifiedLevel(ctx context.Context, tenantID uint64, growth int64) (uint64, bool, error) {
	row, err := r.q(ctx).GetHighestQualifiedMemberLevel(ctx, sqlcstore.GetHighestQualifiedMemberLevelParams{
		TenantID: tenantID, MinGrowth: growth,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, mapMemberErr(err)
	}
	return uint64(row), true, nil
}

func (r *Repository) CreateLevel(ctx context.Context, tenantID uint64, in SaveLevelInput, operatorID uint64) (uint64, error) {
	// The first enabled level becomes the default automatically: until a
	// tenant has an enabled default level, adding or registering a member
	// fails with ErrDefaultLevelMissing. An explicit isDefault still wins,
	// and a disabled first level is never promoted.
	if !in.IsDefault && in.Enabled {
		_, err := r.q(ctx).GetDefaultMemberLevel(ctx, tenantID)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			in.IsDefault = true
		case err != nil:
			return 0, mapMemberErr(err)
		}
	}
	if in.IsDefault {
		if err := r.q(ctx).ClearDefaultMemberLevels(ctx, tenantID); err != nil {
			return 0, mapMemberErr(err)
		}
	}
	id, err := r.q(ctx).CreateMemberLevel(ctx, sqlcstore.CreateMemberLevelParams{
		TenantID: tenantID, Code: in.Code, Name: in.Name, MinGrowth: in.MinGrowth,
		DiscountRate: in.DiscountRate, PointsRate: in.PointsRate, Benefits: in.Benefits,
		IsDefault: in.IsDefault, Enabled: in.Enabled, Remark: in.Remark,
		CreatedBy: operatorID,
	})
	return uint64(id), mapMemberErr(err)
}

func (r *Repository) UpdateLevel(ctx context.Context, tenantID, levelID uint64, in SaveLevelInput, operatorID uint64) error {
	affected, err := r.q(ctx).UpdateMemberLevel(ctx, sqlcstore.UpdateMemberLevelParams{
		TenantID: tenantID, ID: int64(levelID), Name: in.Name, MinGrowth: in.MinGrowth,
		DiscountRate: in.DiscountRate, PointsRate: in.PointsRate, Benefits: in.Benefits,
		Enabled: in.Enabled, Remark: in.Remark, UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrLevelNotFound
	}
	if in.IsDefault {
		if err := r.q(ctx).ClearDefaultMemberLevels(ctx, tenantID); err != nil {
			return mapMemberErr(err)
		}
		if _, err := r.q(ctx).SetMemberLevelDefault(ctx, sqlcstore.SetMemberLevelDefaultParams{
			TenantID: tenantID, ID: int64(levelID), UpdatedBy: operatorID,
		}); err != nil {
			return mapMemberErr(err)
		}
	}
	return nil
}

func (r *Repository) SetLevelEnabled(ctx context.Context, tenantID, levelID uint64, enabled bool, operatorID uint64) error {
	affected, err := r.q(ctx).SetMemberLevelEnabled(ctx, sqlcstore.SetMemberLevelEnabledParams{
		TenantID: tenantID, ID: int64(levelID), Enabled: enabled, UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrLevelNotFound
	}
	return nil
}

// SetLevelDefault promotes an enabled level to the tenant default and clears
// the previous one. A disabled level is refused: new members can only join an
// enabled default level.
func (r *Repository) SetLevelDefault(ctx context.Context, tenantID, levelID, operatorID uint64) error {
	level, err := r.GetLevel(ctx, tenantID, levelID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrLevelNotFound
	}
	if err != nil {
		return mapMemberErr(err)
	}
	if !level.Enabled {
		return ErrLevelDisabled
	}
	if err := r.q(ctx).ClearDefaultMemberLevels(ctx, tenantID); err != nil {
		return mapMemberErr(err)
	}
	affected, err := r.q(ctx).SetMemberLevelDefault(ctx, sqlcstore.SetMemberLevelDefaultParams{
		TenantID: tenantID, ID: int64(levelID), UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrLevelNotFound
	}
	return nil
}

func (r *Repository) DeleteLevel(ctx context.Context, tenantID, levelID, operatorID uint64) error {
	count, err := r.q(ctx).CountMembersOnLevel(ctx, sqlcstore.CountMembersOnLevelParams{
		TenantID: tenantID, LevelID: levelID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if count > 0 {
		return ErrLevelInUse
	}
	affected, err := r.q(ctx).SoftDeleteMemberLevel(ctx, sqlcstore.SoftDeleteMemberLevelParams{
		TenantID: tenantID, ID: int64(levelID), UpdatedBy: operatorID,
	})
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrLevelNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// Ledger
// ---------------------------------------------------------------------------

func (r *Repository) GetLedgerByBiz(ctx context.Context, tenantID uint64, bizType, bizNo string) error {
	_, err := r.q(ctx).GetMemberLedgerByBiz(ctx, sqlcstore.GetMemberLedgerByBizParams{
		TenantID: tenantID, BizType: bizType, BizNo: bizNo,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return mapMemberErr(err)
}

func (r *Repository) InsertLedger(ctx context.Context, in sqlcstore.InsertMemberLedgerParams) error {
	return mapMemberErr(r.q(ctx).InsertMemberLedger(ctx, in))
}

func (r *Repository) ListLedger(ctx context.Context, tenantID, memberUserID uint64, page, pageSize int) ([]LedgerItem, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	rows, err := r.q(ctx).ListMemberLedger(ctx, sqlcstore.ListMemberLedgerParams{
		TenantID: tenantID, MemberUserID: memberUserID,
		Limit: int32(pageSize), Offset: int32((page - 1) * pageSize),
	})
	if err != nil {
		return nil, 0, mapMemberErr(err)
	}
	total, err := r.q(ctx).CountMemberLedger(ctx, sqlcstore.CountMemberLedgerParams{
		TenantID: tenantID, MemberUserID: memberUserID,
	})
	if err != nil {
		return nil, 0, mapMemberErr(err)
	}
	items := make([]LedgerItem, 0, len(rows))
	for _, row := range rows {
		item := LedgerItem{
			ID: uint64(row.ID), MemberUserID: row.MemberUserID, BizType: row.BizType,
			BizNo: row.BizNo, PointsDelta: row.PointsDelta, GrowthDelta: row.GrowthDelta,
			PointsAfter: row.PointsAfter, GrowthAfter: row.GrowthAfter,
			Remark: row.Remark, OperatorID: row.OperatorID, CreatedAt: row.CreatedAt,
		}
		if row.LevelIDAfter.Valid {
			item.LevelIDAfter = uint64(row.LevelIDAfter.Int64)
		}
		items = append(items, item)
	}
	return items, total, nil
}

// ---------------------------------------------------------------------------
// Social identity (user_type='member', core tables)
// ---------------------------------------------------------------------------

type MemberSocialProfile struct {
	ProviderID       uint64
	ExternalUserID   string
	ExternalUsername string
	UnionID          string
	AvatarURL        string
	ProfileRaw       json.RawMessage
}

func (r *Repository) GetMemberProvider(ctx context.Context, providerID uint64) (sqlcstore.GetMemberAuthProviderRow, error) {
	return r.q(ctx).GetMemberAuthProvider(ctx, int64(providerID))
}

func (r *Repository) FindMemberIdentityByExternal(ctx context.Context, providerID uint64, externalUserID string) (uint64, bool, error) {
	row, err := r.q(ctx).GetMemberIdentityByExternal(ctx, sqlcstore.GetMemberIdentityByExternalParams{
		ProviderID: providerID, ExternalUserID: externalUserID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, mapMemberErr(err)
	}
	return row, true, nil
}

func (r *Repository) FindMemberIdentityByUnion(ctx context.Context, providerType, unionID string) (uint64, bool, error) {
	row, err := r.q(ctx).GetMemberIdentityByUnion(ctx, sqlcstore.GetMemberIdentityByUnionParams{
		ProviderType: providerType, UnionID: unionID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, mapMemberErr(err)
	}
	return row, true, nil
}

func (r *Repository) InsertMemberIdentity(ctx context.Context, memberUserID uint64, profile MemberSocialProfile) error {
	return mapMemberErr(r.q(ctx).InsertMemberIdentity(ctx, sqlcstore.InsertMemberIdentityParams{
		UserID: memberUserID, ProviderID: profile.ProviderID,
		ExternalUserID: profile.ExternalUserID, ExternalUsername: profile.ExternalUsername,
		UnionID: profile.UnionID, AvatarUrl: profile.AvatarURL,
		ProfileJson: profileJSON(profile.ProfileRaw),
	}))
}

func profileJSON(raw json.RawMessage) pqtype.NullRawMessage {
	if len(raw) == 0 {
		return pqtype.NullRawMessage{}
	}
	return pqtype.NullRawMessage{RawMessage: raw, Valid: true}
}

func (r *Repository) CountMemberIdentities(ctx context.Context, memberUserID uint64) (int64, error) {
	return r.q(ctx).CountMemberIdentitiesByUser(ctx, memberUserID)
}

func (r *Repository) DeleteMemberIdentity(ctx context.Context, identityID uint64) error {
	affected, err := r.q(ctx).DeleteMemberIdentity(ctx, int64(identityID))
	if err != nil {
		return mapMemberErr(err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) GetMemberIdentity(ctx context.Context, identityID uint64) (sqlcstore.GetMemberIdentityByIDRow, error) {
	return r.q(ctx).GetMemberIdentityByID(ctx, int64(identityID))
}

// ---------------------------------------------------------------------------
// Mappers
// ---------------------------------------------------------------------------

func mapMemberItem(row sqlcstore.ListMemberTenantLinksRow) MemberItem {
	providers := make([]string, 0)
	if row.SocialProviders != "" {
		for _, provider := range strings.Split(row.SocialProviders, ",") {
			if provider = strings.TrimSpace(provider); provider != "" {
				providers = append(providers, provider)
			}
		}
	}
	item := MemberItem{
		ID: row.MemberUserID, TenantID: row.TenantID, Nickname: row.Nickname,
		Mobile: row.Mobile, Email: row.Email, SocialProviders: providers,
		UserEnabled: row.UserEnabled, RegisteredAt: row.RegisteredAt,
		LevelID: row.LevelID, LevelName: row.LevelName, LevelCode: row.LevelCode,
		DiscountRate: row.DiscountRate, PointsRate: row.PointsRate,
		Growth: row.Growth, Points: row.Points, Source: row.Source,
		SourceChannel: row.SourceChannel,
		Enabled:       row.Enabled, JoinedAt: row.JoinedAt, Remark: row.Remark,
	}
	if row.AvatarFileID.Valid {
		item.AvatarFileID = uint64(row.AvatarFileID.Int64)
	}
	if row.LastActiveAt.Valid {
		stamp := row.LastActiveAt.Time
		item.LastActiveAt = &stamp
	}
	return item
}

func mapLevelItem(row sqlcstore.MemberLevel) LevelItem {
	benefits := row.Benefits
	if len(benefits) == 0 {
		benefits = json.RawMessage("[]")
	}
	return LevelItem{
		ID: uint64(row.ID), Code: row.Code, Name: row.Name, MinGrowth: row.MinGrowth,
		DiscountRate: row.DiscountRate, PointsRate: row.PointsRate, Benefits: benefits,
		IsDefault: row.IsDefault, Enabled: row.Enabled, Remark: row.Remark,
	}
}

// memberKeyword splits a list search keyword into a LIKE pattern and, when the
// keyword is a (possibly zero-padded) member number, the exact member id. The
// exact id lets member-number search hit the primary key instead of casting the
// id to text for a leading-wildcard LIKE.
func memberKeyword(keyword string) (sql.NullString, sql.NullInt64) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return sql.NullString{}, sql.NullInt64{}
	}
	pattern := sql.NullString{String: "%" + keyword + "%", Valid: true}
	var memberID sql.NullInt64
	allDigits := len(keyword) <= 20
	for i := 0; i < len(keyword) && allDigits; i++ {
		if keyword[i] < '0' || keyword[i] > '9' {
			allDigits = false
		}
	}
	if allDigits {
		if parsed, err := strconv.ParseUint(keyword, 10, 63); err == nil && parsed > 0 {
			memberID = sql.NullInt64{Int64: int64(parsed), Valid: true}
		}
	}
	return pattern, memberID
}

func mapMemberErr(err error) error {
	if err == nil {
		return nil
	}
	logx.Errorf("member repo: %v", err)
	switch store.ConstraintName(err) {
	case "uk_member_user_mobile":
		return ErrMobileTaken
	case "uk_member_user_email":
		return ErrEmailTaken
	case "uk_member_level_code":
		return ErrLevelCodeExists
	case "uk_member_level_growth":
		return ErrLevelGrowthExists
	case "uk_member_level_default":
		return ErrLevelDefaultConflict
	case "uk_member_ledger_biz", "uk_social_user_external", "uk_social_user_user",
		"member_tenant_member_pkey":
		return ErrDuplicate
	}
	return err
}
