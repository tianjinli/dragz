// Package store is the data-access layer. Business SQL lives in queries/*.sql
// and is generated into internal/store/sqlc; the files here map those rows
// onto the domain types the rest of the application uses.
package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// AuthRepository is the PostgreSQL implementation of the authentication, authorization and account repositories. Every query it exposes comes from queries/*.sql via sqlc.
type AuthRepository struct {
	db         *DB
	platformDB *DB
	queries    *sqlcstore.Queries
	dictCache  dictCache
}

// SetPlatformDB installs the cross-tenant identity for policy loading.
func (r *AuthRepository) SetPlatformDB(db *DB) {
	if db != nil {
		r.platformDB = db
	}
}

func (r *AuthRepository) platformHandle() *DB {
	if r != nil && r.platformDB != nil {
		return r.platformDB
	}
	if r == nil {
		return nil
	}
	return r.db
}

// User is the credential record used during login. It is never serialised to a client: the admin API exposes UserDetail instead.
type User struct {
	ID                 uint64
	Username           string
	PasswordHash       string
	Nickname           string
	Email              string
	Mobile             string
	Gender             int8
	Birthday           sql.NullTime
	Bio                string
	Enabled            bool
	IsSuperAdmin       bool
	MustChangePassword bool
	// PasswordUsable is false for OAuth auto-registered accounts: their hash
	// is random and unlearnable, so they cannot sign in with a password and
	// must keep at least one third-party binding.
	PasswordUsable     bool
	FailedLoginCount   int
	LockedUntil        sql.NullTime
	TokenVersion       int64
	AvatarFileID       sql.NullInt64
	CreatedAt          time.Time
	UpdatedAt          time.Time
	LastLoginAt        sql.NullTime
	PasswordChangedAt  sql.NullTime
}

// SelfProfileInput is the subset of fields a user may change without contact verification.
type SelfProfileInput struct {
	Nickname      string
	Gender        sql.NullInt16
	Birthday      sql.NullTime
	ClearBirthday bool
	Bio           sql.NullString
	AvatarFileID  sql.NullInt64
}

// RefreshSession is one refresh-token row, resolved by the hash of the token the client presented.
// Tenant lives on the access token (tid), not on the refresh row.
type RefreshSession struct {
	ID     uint64
	UserID uint64
	// TenantID is the tenant the session was opened in. Zero means the token
	// predates migration 017 and the caller must re-derive the tenant.
	TenantID  sql.NullInt64
	Username  string
	TokenHash string
	FamilyID  string
	ExpiresAt time.Time
	RevokedAt sql.NullTime
}

// Menu is a sidebar node. Permission buttons never reach it: both menu queries filter type <> 'button'.
type Menu struct {
	ID        uint64
	ParentID  uint64
	Type      string
	Name      string
	Code      string
	RoutePath string
	Component string
	Redirect  string
	Icon      string
	Sort      int
}

// NewAuthRepository binds the generated queries to a database handle.
func NewAuthRepository(db *DB) *AuthRepository {
	return &AuthRepository{db: db, queries: sqlcstore.New(newSessionDBTX(db))}
}

// CountUsers reports how many active users exist. Bootstrap uses it to decide whether the seeded administrator still has to be created.
func (r *AuthRepository) CountUsers() (int64, error) {
	ctx := ctxkey.WithRLSBypass(context.Background(), true)
	return r.queries.CountActiveUsers(ctx)
}

// CreateBootstrapAdmin inserts the first administrator and grants it role 1 in one transaction, so a half-created admin cannot exist.
func (r *AuthRepository) CreateBootstrapAdmin(username, passwordHash string) error {
	// The bootstrap administrator belongs to the default tenant, which
	// migrations/013 creates with id 1. The tenant is set explicitly rather
	// than left to a trigger default: app_fill_tenant_id refuses to guess.
	ctx := ctxkey.WithTenantID(ctxkey.WithRLSBypass(context.Background(), true), 1)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	userID, err := q.CreateBootstrapAdmin(ctx, sqlcstore.CreateBootstrapAdminParams{
		Username: username, PasswordHash: passwordHash,
	})
	if err != nil {
		return err
	}
	if err := q.InsertUserRole(ctx, sqlcstore.InsertUserRoleParams{UserID: uint64(userID), RoleID: 1}); err != nil {
		return err
	}
	// The account is global; membership is what makes it visible in tenant 1.
	// The bootstrap administrator administers that tenant, which is what the
	// default deployment is.
	if err := q.UpsertTenantMember(ctx, sqlcstore.UpsertTenantMemberParams{
		TenantID: 1, UserID: uint64(userID), IsTenantAdmin: true, Enabled: true,
		// Bootstrap runs before any request exists, so there is no actor.
		Actor: ActorUnknown,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// FindUserByUsername loads the credentials of one account. An unknown name surfaces as sql.ErrNoRows, which the login flow treats as "invalid credentials".
func (r *AuthRepository) FindUserByUsername(ctx context.Context, username string) (User, error) {
	row, err := r.queries.GetUserByUsername(ctx, username)
	if err != nil {
		return User{}, err
	}
	return mapAuthUserByUsername(row), nil
}

// FindUserByID loads the credentials of one account by primary key.
// FindActiveUserIDByEmail resolves a live account by email (case-insensitive).
// sql.ErrNoRows means no such user.
func (r *AuthRepository) FindActiveUserIDByEmail(ctx context.Context, email string) (uint64, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return 0, sql.ErrNoRows
	}
	id, err := r.queries.FindUserIDByEmail(ctx, email)
	if err != nil {
		return 0, err
	}
	return uint64(id), nil
}

func (r *AuthRepository) FindUserByID(ctx context.Context, userID uint64) (User, error) {
	row, err := r.queries.GetUserByID(ctx, int64(userID))
	if err != nil {
		return User{}, err
	}
	return mapAuthUser(row), nil
}

// UpdateSelfProfile writes nickname / birthday / gender / bio / avatar. Email
// and mobile go through verified contact endpoints so a basic-profile save
// cannot change login identities.
func (r *AuthRepository) UpdateSelfProfile(ctx context.Context, userID uint64, input SelfProfileInput) error {
	affected, err := r.queries.UpdateSelfProfile(ctx, sqlcstore.UpdateSelfProfileParams{
		Nickname: input.Nickname, AvatarFileID: input.AvatarFileID, Gender: input.Gender,
		ClearBirthday: sql.NullBool{Bool: input.ClearBirthday, Valid: true},
		Birthday:      input.Birthday, Bio: input.Bio,
		UpdatedBy: actorID(ctx), ID: int64(userID),
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// UpdateSelfEmail sets the account email after a verification code has been checked.
func (r *AuthRepository) UpdateSelfEmail(ctx context.Context, userID uint64, email string) error {
	affected, err := r.queries.UpdateSelfEmail(ctx, sqlcstore.UpdateSelfEmailParams{
		Email: email, UpdatedBy: actorID(ctx), ID: int64(userID),
	})
	if err != nil {
		return wrapDuplicate(err)
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// UpdateSelfMobile sets the account mobile after a verification code has been checked.
func (r *AuthRepository) UpdateSelfMobile(ctx context.Context, userID uint64, mobile string) error {
	affected, err := r.queries.UpdateSelfMobile(ctx, sqlcstore.UpdateSelfMobileParams{
		Mobile: mobile, UpdatedBy: actorID(ctx), ID: int64(userID),
	})
	if err != nil {
		return wrapDuplicate(err)
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// FindActiveUserIDByMobile resolves a live account by mobile. sql.ErrNoRows means none.
func (r *AuthRepository) FindActiveUserIDByMobile(ctx context.Context, mobile string) (uint64, error) {
	mobile = strings.TrimSpace(mobile)
	if mobile == "" {
		return 0, sql.ErrNoRows
	}
	id, err := r.queries.FindUserIDByMobile(ctx, mobile)
	if err != nil {
		return 0, err
	}
	return uint64(id), nil
}

// ChangeSelfPassword replaces the password hash and revokes every refresh token of the user, so other devices are logged out.
// oldHash is part of the UPDATE predicate: a concurrent change (or an admin
// reset) makes this compare-and-swap fail instead of overwriting the winner.
func (r *AuthRepository) ChangeSelfPassword(ctx context.Context, userID uint64, oldHash, passwordHash string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	affected, err := q.ChangeSelfPassword(ctx, sqlcstore.ChangeSelfPasswordParams{
		PasswordHash: passwordHash, ID: int64(userID), PasswordHash_2: oldHash,
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrPasswordConflict
	}
	if err := q.RevokeUserRefreshTokens(ctx, sqlcstore.RevokeUserRefreshTokensParams{
		RevokeReason: "password changed", UserID: userID,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// RecordLoginFailure increments the failure counter (and optionally sets a lock) and writes the failure to the login log in one transaction.
//
// tenantID names the tenant the attempt belongs to; 0 means the username did
// not resolve to an account. The transaction runs on that tenant so the login
// log's RLS WITH CHECK can assert the row really lands where it claims to:
// passing 0 while the session is scoped elsewhere is rejected, not silently
// rewritten.
func (r *AuthRepository) RecordLoginFailure(ctx context.Context, tenantID uint64, username, ip, userAgent, reason string, lockUntil *time.Time) error {
	if tenantID != 0 {
		ctx = ctxkey.WithTenantID(ctx, tenantID)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if lockUntil == nil {
		err = q.IncrementFailedLogin(ctx, username)
	} else {
		err = q.IncrementFailedLoginWithLock(ctx, sqlcstore.IncrementFailedLoginWithLockParams{
			LockedUntil: sql.NullTime{Time: *lockUntil, Valid: true},
			Username:    username,
		})
	}
	if err != nil {
		return err
	}
	if err := q.InsertLoginLogFailure(ctx, sqlcstore.InsertLoginLogFailureParams{
		TenantID: tenantID, Username: username, FailureReason: reason, Ip: ip, UserAgent: userAgent,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// ClearLoginFailures resets the failed-login counter and lock window after a successful unlock.
func (r *AuthRepository) ClearLoginFailures(ctx context.Context, userID uint64) error {
	return r.queries.ClearFailedLogin(ctx, int64(userID))
}

// RecordLoginSuccess stamps the last login and appends the success entry to the login log in one transaction.
// tenantID is the tenant the session was issued for, and the transaction runs
// under it so the login log row passes the tenant policy.
func (r *AuthRepository) RecordLoginSuccess(ctx context.Context, userID, tenantID uint64, username, ip, userAgent string) error {
	if tenantID != 0 {
		ctx = ctxkey.WithTenantID(ctx, tenantID)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if err := q.RecordLoginSuccessUser(ctx, sqlcstore.RecordLoginSuccessUserParams{
		LastLoginIp: ip, ID: int64(userID),
	}); err != nil {
		return err
	}
	if err := q.InsertLoginLogSuccess(ctx, sqlcstore.InsertLoginLogSuccessParams{
		TenantID: tenantID,
		UserID:   sql.NullInt64{Int64: int64(userID), Valid: true},
		Username: username, Ip: ip, UserAgent: userAgent,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveRefreshToken stores a refresh token issued by an interactive login and
// returns the new session row id (embedded in the access JWT as sid).
// tenantID is recorded so a later refresh stays in the tenant the user logged
// into instead of falling back to their first membership.
func (r *AuthRepository) SaveRefreshToken(ctx context.Context, userID, tenantID uint64, tokenHash, familyID, deviceID, deviceName, ip, userAgent string, expiresAt time.Time) (uint64, error) {
	id, err := r.queries.InsertRefreshToken(ctx, sqlcstore.InsertRefreshTokenParams{
		UserID: userID, TenantID: optionalUint64Null(tenantID), TokenHash: tokenHash, FamilyID: familyID,
		DeviceID: deviceID, DeviceName: deviceName, Ip: ip, UserAgent: userAgent, ExpiresAt: expiresAt,
	})
	return uint64(id), err
}

// SaveExternalRefreshToken stores a refresh token issued through an external identity provider, recording which method was used.
func (r *AuthRepository) SaveExternalRefreshToken(ctx context.Context, userID, tenantID uint64, tokenHash, familyID, loginMethod, ip, userAgent string, expiresAt time.Time) (uint64, error) {
	id, err := r.queries.InsertExternalRefreshToken(ctx, sqlcstore.InsertExternalRefreshTokenParams{
		UserID: userID, TenantID: optionalUint64Null(tenantID), TokenHash: tokenHash, FamilyID: familyID,
		LoginMethod: loginMethod, Ip: ip, UserAgent: userAgent, ExpiresAt: expiresAt,
	})
	return uint64(id), err
}

// FindRefreshSession resolves a refresh token by hash.
func (r *AuthRepository) FindRefreshSession(ctx context.Context, tokenHash string) (RefreshSession, error) {
	row, err := r.queries.FindRefreshSession(ctx, tokenHash)
	if err != nil {
		return RefreshSession{}, err
	}
	return refreshSessionFromRow(row.ID, row.UserID, row.TenantID, row.Username, row.TokenHash, row.FamilyID, row.ExpiresAt, row.RevokedAt), nil
}

// FindRefreshSessionByID resolves a refresh token by primary key (access JWT sid).
func (r *AuthRepository) FindRefreshSessionByID(ctx context.Context, sessionID uint64) (RefreshSession, error) {
	row, err := r.queries.FindRefreshSessionByID(ctx, int64(sessionID))
	if err != nil {
		return RefreshSession{}, err
	}
	return refreshSessionFromRow(row.ID, row.UserID, row.TenantID, row.Username, row.TokenHash, row.FamilyID, row.ExpiresAt, row.RevokedAt), nil
}

func refreshSessionFromRow(id int64, userID uint64, tenantID sql.NullInt64, username, tokenHash, familyID string, expiresAt time.Time, revokedAt sql.NullTime) RefreshSession {
	return RefreshSession{
		ID: uint64(id), UserID: userID, TenantID: tenantID, Username: username,
		TokenHash: tokenHash, FamilyID: familyID, ExpiresAt: expiresAt, RevokedAt: revokedAt,
	}
}

// RotateRefreshToken marks the old token used and inserts its replacement in one transaction.
// It returns the new session row id. If the old row was already rotated, ErrTokenReused is returned and the caller must revoke the whole family.
func (r *AuthRepository) RotateRefreshToken(ctx context.Context, oldID uint64, userID, tenantID uint64, tokenHash, familyID, deviceID, deviceName, ip, userAgent string, expiresAt time.Time) (uint64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	affected, err := q.MarkRefreshTokenRotated(ctx, int64(oldID))
	if err != nil {
		return 0, err
	}
	if affected != 1 {
		return 0, ErrTokenReused
	}
	id, err := q.InsertRefreshToken(ctx, sqlcstore.InsertRefreshTokenParams{
		UserID: userID, TenantID: optionalUint64Null(tenantID), TokenHash: tokenHash, FamilyID: familyID,
		DeviceID: deviceID, DeviceName: deviceName, Ip: ip, UserAgent: userAgent, ExpiresAt: expiresAt,
	})
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return uint64(id), nil
}

// RevokeRefreshToken revokes one refresh token by hash. Same as RevokeSession:
// the user's token version moves so that login's access token is rejected
// immediately. Missing or already-revoked tokens are treated as success.
func (r *AuthRepository) RevokeRefreshToken(ctx context.Context, tokenHash, reason string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	userID, err := q.RevokeRefreshTokenByHash(ctx, sqlcstore.RevokeRefreshTokenByHashParams{
		RevokeReason: reason, TokenHash: tokenHash,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if err := q.BumpUserTokenVersion(ctx, int64(userID)); err != nil {
		return err
	}
	return tx.Commit()
}

// RevokeRefreshFamily revokes every token in a rotation family, which is how a detected replay is contained.
func (r *AuthRepository) RevokeRefreshFamily(ctx context.Context, familyID, reason string) error {
	return r.queries.RevokeRefreshFamily(ctx, sqlcstore.RevokeRefreshFamilyParams{
		RevokeReason: reason, FamilyID: familyID,
	})
}

// RolePermissionPolicy is one Casbin policy row: a role, its tenant domain and a permission code it holds.
type RolePermissionPolicy struct {
	RoleID         uint64
	TenantID       uint64
	PermissionCode string
}

// UserRoleIDs returns the IDs of the user's enabled, non-deleted roles in one tenant.
func (r *AuthRepository) UserRoleIDs(ctx context.Context, userID, tenantID uint64) ([]uint64, error) {
	return r.queries.ListUserRoleIDsActive(ctx, sqlcstore.ListUserRoleIDsActiveParams{
		UserID: userID, TenantID: tenantID,
	})
}

// UserRoleIDsIncludingDisabled lists every role id assigned to the user on
// the current tenant, including disabled roles. UpdateMember uses it to
// grandfather references already present before the edit.
func (r *AuthRepository) UserRoleIDsIncludingDisabled(ctx context.Context, userID uint64) ([]uint64, error) {
	return r.queries.ListUserRoleIDs(ctx, userID)
}

// UserRole is one role the account holds. The code addresses the preset
// translation (role.<code>); the name is the source-language text stored on the
// row, used as the fallback when no translation exists.
type UserRole struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// requestTenantID is the tenant stored on ctx. A missing value is 0, so a
// request with no tenant matches no tenant-scoped role grant.
func requestTenantID(ctx context.Context) uint64 {
	id, ok := ctxkey.TenantIDFrom(ctx)
	if !ok {
		return 0
	}
	return id
}

// UserRoles returns the user's enabled roles, in display order, for the tenant on ctx.
func (r *AuthRepository) UserRoles(ctx context.Context, userID uint64) ([]UserRole, error) {
	rows, err := r.queries.ListUserRoles(ctx, sqlcstore.ListUserRolesParams{
		UserID: userID, TenantID: requestTenantID(ctx),
	})
	if err != nil {
		return nil, err
	}
	roles := make([]UserRole, 0, len(rows))
	for _, row := range rows {
		roles = append(roles, UserRole{Code: row.Code, Name: row.Name})
	}
	return roles, nil
}

// UserPositions lists the positions assigned to one user, disabled included.
// The code keys the preset translation ("post.<code>") and the name is the
// source-language fallback. enabled is carried along because a disabled
// position is still held by the member (see PositionRef).
func (r *AuthRepository) UserPositions(ctx context.Context, userID uint64) ([]PositionRef, error) {
	rows, err := r.queries.ListUserPositions(ctx, sqlcstore.ListUserPositionsParams{
		UserID: userID, TenantID: requestTenantID(ctx),
	})
	if err != nil {
		return nil, err
	}
	positions := make([]PositionRef, 0, len(rows))
	for _, row := range rows {
		positions = append(positions, PositionRef{
			ID: uint64(row.ID), Code: row.Code, Name: row.Name, Enabled: row.Enabled,
		})
	}
	return positions, nil
}

// DepartmentRef resolves a nullable department reference to its code and name,
// returning an empty ref when the user has no department. The code keys the
// translation record ("dept.<code>"); the name is the source-language text.
func (r *AuthRepository) DepartmentRef(ctx context.Context, departmentID sql.NullInt64) (NamedRef, error) {
	if !departmentID.Valid {
		return NamedRef{}, nil
	}
	row, err := r.queries.GetDepartmentNameByID(ctx, departmentID.Int64)
	if errors.Is(err, sql.ErrNoRows) {
		return NamedRef{}, nil
	}
	if err != nil {
		return NamedRef{}, err
	}
	return NamedRef{Code: row.Code, Name: row.Name}, nil
}

// UserDepartmentRef resolves the department of the user inside the tenant on
// ctx. Department belongs to the tenant membership, not to the global account.
func (r *AuthRepository) UserDepartmentRef(ctx context.Context, userID uint64) (NamedRef, error) {
	departmentID, err := r.queries.GetUserDepartmentID(ctx, sqlcstore.GetUserDepartmentIDParams{
		UserID: int64(userID), TenantID: requestTenantID(ctx),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return NamedRef{}, nil
	}
	if err != nil {
		return NamedRef{}, err
	}
	return r.DepartmentRef(ctx, departmentID)
}

// PermissionCodes returns the button codes granted to the user inside the tenant on ctx.
// A super administrator short-circuits to the wildcard.
//
// Grants are normally already confined to the plan bound (SaveRoleGrants
// refuses anything else and a plan edit trims what it removed), but a role
// granted before the plan existed would still carry codes outside it, so the
// result is intersected with the bound as well.
func (r *AuthRepository) PermissionCodes(ctx context.Context, userID uint64, superAdmin bool) ([]string, error) {
	if superAdmin {
		return []string{"*"}, nil
	}
	codes, err := r.queries.ListUserPermissionCodes(ctx, sqlcstore.ListUserPermissionCodesParams{
		UserID: userID, TenantID: requestTenantID(ctx),
	})
	if err != nil {
		return nil, err
	}
	bound, err := r.requestMenuBound(ctx)
	if err != nil {
		return nil, err
	}
	if bound == nil {
		return codes, nil
	}
	allowed, err := boundPermissionCodes(ctx, r.platformHandle(), bound)
	if err != nil {
		return nil, err
	}
	filtered := make([]string, 0, len(codes))
	for _, code := range codes {
		if _, ok := allowed[code]; ok {
			filtered = append(filtered, code)
		}
	}
	return filtered, nil
}

// Menus returns the sidebar tree source rows for one user, or every visible menu for a super administrator. Pruning of disabled plugins happens in SQL.
//
// The workbench (code=dashboard, /analytics) is always included for signed-in
// accounts: it is the default home and must not depend on role grants or the
// plan menu bound.
func (r *AuthRepository) Menus(ctx context.Context, userID uint64, superAdmin bool) ([]Menu, error) {
	var menus []Menu
	if superAdmin {
		rows, err := r.queries.ListAllVisibleMenus(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			menus = append(menus, Menu{
				ID: uint64(row.ID), ParentID: row.ParentID, Type: row.Type, Name: row.Name, Code: row.Code,
				RoutePath: row.RoutePath, Component: row.Component, Redirect: row.Redirect,
				Icon: row.Icon, Sort: int(row.Sort),
			})
		}
		return ensureWorkbenchMenu(ctx, r, menus)
	}
	rows, err := r.queries.ListUserVisibleMenus(ctx, sqlcstore.ListUserVisibleMenusParams{
		UserID: userID, TenantID: requestTenantID(ctx),
	})
	if err != nil {
		return nil, err
	}
	bound, err := r.requestMenuBound(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if bound != nil {
			if _, ok := bound[uint64(row.ID)]; !ok {
				continue
			}
		}
		menus = append(menus, Menu{
			ID: uint64(row.ID), ParentID: row.ParentID, Type: row.Type, Name: row.Name, Code: row.Code,
			RoutePath: row.RoutePath, Component: row.Component, Redirect: row.Redirect,
			Icon: row.Icon, Sort: int(row.Sort),
		})
	}
	if menus == nil {
		menus = []Menu{}
	}
	return ensureWorkbenchMenu(ctx, r, menus)
}

var workbenchMenuSQL = sqlQuery("MenusSelectSysMenu")

// ensureWorkbenchMenu prepends the workbench page when role grants or the plan
// bound omitted it. No-op when the row is already present or the menu is off.
func ensureWorkbenchMenu(ctx context.Context, r *AuthRepository, menus []Menu) ([]Menu, error) {
	for _, menu := range menus {
		if menu.Code == "dashboard" || menu.RoutePath == "/analytics" {
			return menus, nil
		}
	}
	var item Menu
	var sort int32
	err := DBTX(ctx, r.db).QueryRowContext(ctx, workbenchMenuSQL).Scan(
		&item.ID, &item.ParentID, &item.Type, &item.Name, &item.Code,
		&item.RoutePath, &item.Component, &item.Redirect, &item.Icon, &sort,
	)
	if err == sql.ErrNoRows {
		return menus, nil
	}
	if err != nil {
		return nil, err
	}
	item.Sort = int(sort)
	return append([]Menu{item}, menus...), nil
}
