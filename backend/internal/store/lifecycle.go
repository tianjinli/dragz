package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"

	"github.com/lib/pq"
)

// This file is the tenant lifecycle: self-service signup, invitations,
// membership management and the plan snapshot that a subscription is sold at.
//
// Everything here that crosses a tenant boundary (signup has no tenant yet, an
// invitation is looked up by token before the caller is a member) runs on the
// platform identity through platformTx. Everything that operates inside one
// tenant runs through sessionTx so row-level security still applies.

// SignupInput is one self-service registration. PasswordHash is already
// bcrypt-hashed by the caller: this layer never sees a plaintext password.
type SignupInput struct {
	TenantCode   string
	TenantName   string
	Username     string
	PasswordHash string
	Email        string
	Mobile       string
	Nickname     string
	// PlanCode is the plan the tenant starts on. Empty means the lowest-sorted
	// active plan.
	PlanCode string
}

// SignupResult identifies what signup created.
type SignupResult struct {
	TenantID   uint64 `json:"tenantId"`
	TenantCode string `json:"tenantCode"`
	TenantName string `json:"tenantName"`
	UserID     uint64 `json:"userId"`
}

// InviteStatus values. pending is the only live state.
const (
	InvitePending  = "pending"
	InviteAccepted = "accepted"
	InviteRevoked  = "revoked"
	InviteExpired  = "expired"
)

// Invite is one invitation row plus the tenant name the invite link shows.
type Invite struct {
	ID         uint64 `json:"id"`
	TenantID   uint64 `json:"tenantId"`
	TenantName string `json:"tenantName,omitempty"`
	Email      string `json:"email"`
	// InvitedUserID is legacy (email invites leave it zero). Older rows may
	// still bind a specific account; AcceptInvite keeps that check.
	InvitedUserID uint64 `json:"invitedUserId,omitempty"`
	// HasTargetUser is derived for preview of legacy user-targeted invites.
	HasTargetUser bool       `json:"hasTargetUser,omitempty"`
	RoleIDs       []int64    `json:"roleIds"`
	DepartmentID  *uint64    `json:"departmentId,omitempty"`
	PositionIDs   []int64    `json:"positionIds"`
	IsTenantAdmin bool       `json:"isTenantAdmin"`
	Status        string     `json:"status"`
	InvitedBy     uint64     `json:"invitedBy"`
	ExpiresAt     time.Time  `json:"expiresAt"`
	AcceptedBy    *uint64    `json:"acceptedBy,omitempty"`
	AcceptedAt    *time.Time `json:"acceptedAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	// Server-side email delivery of the invite link. Empty means the invite
	// predates delivery tracking or mail was disabled when it was created.
	DeliveryStatus string     `json:"deliveryStatus,omitempty"`
	DeliveredAt    *time.Time `json:"deliveredAt,omitempty"`
	DeliveryError  string     `json:"deliveryError,omitempty"`
	// Names resolved for the audit list; empty when the referenced row is gone.
	RoleNames      []string `json:"roleNames"`
	DepartmentName string   `json:"departmentName"`
	PositionNames  []string `json:"positionNames"`
}

// Invite delivery statuses, written by the async invite mail sender.
const (
	// InviteMailPending means the send is in flight (or the process died
	// mid-send; the invite UI shows it as "sending").
	InviteMailPending = "pending"
	// InviteMailSent means the SMTP engine accepted the message.
	InviteMailSent = "sent"
	// InviteMailFailed means the engine returned an error; DeliveryError has it.
	InviteMailFailed = "failed"
	// InviteMailSkipped means the send was not attempted: no recipient
	// address, no usable link origin, or an incomplete SMTP account. It is
	// not a delivery failure; the admin copies the link manually instead.
	InviteMailSkipped = "skipped"
)

// InviteInput creates one invitation.
type InviteInput struct {
	TenantID      uint64
	Email         string
	InvitedUserID uint64
	RoleIDs       []int64
	DepartmentID  *uint64
	PositionIDs   []int64
	TenantAdmin   bool
	InvitedBy     uint64
	TTL           time.Duration
}

// Member is one membership row joined with the global account.
type Member struct {
	UserID        uint64    `json:"userId"`
	Username      string    `json:"username"`
	Nickname      string    `json:"nickname"`
	Email         string    `json:"email"`
	Mobile        string    `json:"mobile"`
	AvatarFileID  *uint64   `json:"avatarFileId"`
	DepartmentID  *uint64   `json:"departmentId,omitempty"`
	DeptName      string    `json:"deptName"`
	IsTenantAdmin bool      `json:"isTenantAdmin"`
	Enabled       bool      `json:"enabled"`
	RoleCodes     []string  `json:"roleCodes"`
	RoleNames     []string  `json:"roleNames"`
	PostNames     []string  `json:"postNames"`
	PositionIDs   []int64   `json:"positionIds"`
	CreatedAt     time.Time `json:"createdAt"`
}

// MemberUpdate carries the fields a caller may change. nil means "leave it".
type MemberUpdate struct {
	Enabled       *bool
	IsTenantAdmin *bool
	DepartmentID  *uint64
	// RoleIDs replaces the member's role set when non-nil.
	RoleIDs []int64
	// PositionIDs replaces the member's position set when non-nil.
	PositionIDs []int64
}

// usagePeriodTotal is the period key for gauges (storage, seats). Counters
// that reset (API calls) use a date.
const usagePeriodTotal = "total"

// SignupTenant creates a tenant, its first administrator and everything that
// tenant needs to be usable: a root department, an administrator role with
// every menu grant, a trial subscription pinned to a plan snapshot, and the
// plan's quotas.
//
// It is a platform operation: no tenant session exists yet, so all writes
// carry an explicit tenant_id and run with the RLS bypass identity.
func (r *TenantRepository) SignupTenant(ctx context.Context, in SignupInput) (SignupResult, error) {
	code := strings.TrimSpace(in.TenantCode)
	name := strings.TrimSpace(in.TenantName)
	username := strings.TrimSpace(in.Username)
	if code == "" || name == "" || username == "" || in.PasswordHash == "" {
		return SignupResult{}, ErrNotFound
	}
	Nickname := strings.TrimSpace(in.Nickname)
	if Nickname == "" {
		Nickname = username
	}
	out := SignupResult{TenantCode: code, TenantName: name}
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		if err := tx.QueryRowContext(ctx, `
INSERT INTO sys_tenant (code, name, enabled, slug)
VALUES ($1, $2, TRUE, $3)
RETURNING id`, code, name, SlugFromCode(code)).Scan(&out.TenantID); err != nil {
			return wrapDuplicate(err)
		}
		provision, err := provisionTenant(ctx, tx, out.TenantID, ProvisionPlan{Code: in.PlanCode, Trial: true})
		if err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `
INSERT INTO sys_user (username, password_hash, nickname, email, mobile, enabled, must_change_password)
VALUES ($1, $2, $3, $4, $5, TRUE, FALSE)
RETURNING id`, username, in.PasswordHash, Nickname, in.Email, in.Mobile).Scan(&out.UserID); err != nil {
			return wrapDuplicate(err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_tenant_member (tenant_id, user_id, is_tenant_admin, enabled)
VALUES ($1, $2, TRUE, TRUE)`, out.TenantID, out.UserID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
VALUES ($1, $2, $3, $4) ON CONFLICT (user_id, role_id) DO NOTHING`,
			out.TenantID, out.UserID, provision.adminRoleID, actorID(ctx)); err != nil {
			return err
		}
		// The owner occupies one seat from the moment the tenant exists.
		_, err = tx.ExecContext(ctx, `
UPDATE sys_tenant_quota SET used_value = 1, updated_at = NOW()
WHERE tenant_id = $1 AND quota_key = 'seats'`, out.TenantID)
		return err
	})
	if err != nil {
		return SignupResult{}, err
	}
	return out, nil
}

// provisionResult is what a fresh tenant needs from provisioning.
type provisionResult struct {
	adminRoleID uint64
	planID      uint64
}

// ProvisionPlan is how a new tenant is put on a plan.
//
// ID wins over Code. Both zero means "the lowest-sorted active plan". ExpiresAt
// opens an active subscription that ends at that instant. Trial (signup) opens
// a 14-day trial when ExpiresAt is zero.
type ProvisionPlan struct {
	ID        uint64
	Code      string
	Trial     bool
	ExpiresAt time.Time
}

// provisionTenant seeds a new tenant. It is used by both self-service signup
// and the platform console: a tenant created by an operator has to be as
// usable as one created by signup, otherwise the console creates dead tenants.
func provisionTenant(ctx context.Context, tx *Tx, tenantID uint64, plan ProvisionPlan) (provisionResult, error) {
	var out provisionResult
	planID, err := resolveProvisionPlanID(ctx, tx, plan)
	if err != nil {
		return out, err
	}
	out.planID = planID
	// Administrator role. Plan-bounded menu grants are inserted here rather
	// than derived at request time: permissions are role_menu button rows, so
	// an empty grant set would leave the tenant owner unable to do anything.
	err = tx.QueryRowContext(ctx, `
INSERT INTO sys_role (tenant_id, code, name, data_scope, sort, enabled, is_system, remark)
VALUES ($1, 'tenant_admin', '租户管理员', 0, 0, TRUE, TRUE, '租户内置管理员角色')
RETURNING id`, tenantID).Scan(&out.adminRoleID)
	if err != nil {
		return out, err
	}
	// The plan bound only: tenant_admin must not inherit platform, menu CRUD,
	// or user-management pages. Buttons under bound pages are included via the
	// recursive grant helper. planID 0 falls back to the built-in page list.
	if err := grantTenantAdminRoleMenus(ctx, tx, tenantID, out.adminRoleID, planID); err != nil {
		return out, err
	}
	if err := provisionSubscription(ctx, tx, tenantID, planID, plan.Trial, plan.ExpiresAt); err != nil {
		return out, err
	}
	return out, nil
}

// resolveProvisionPlanID turns a ProvisionPlan into a plan id. A configured but
// disabled plan is ErrNotFound: an operator who picked plan 7 must not silently
// get plan 1. An unknown plan *code* still falls back to the default, because a
// stale code is a signup link problem, not an operator decision.
func resolveProvisionPlanID(ctx context.Context, tx *Tx, in ProvisionPlan) (uint64, error) {
	if in.ID != 0 {
		var id uint64
		err := tx.QueryRowContext(ctx, `SELECT id FROM sys_plan WHERE id = $1 AND enabled = TRUE`, in.ID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return id, err
	}
	query := `SELECT id FROM sys_plan WHERE enabled = TRUE`
	args := []any{}
	if code := strings.TrimSpace(in.Code); code != "" {
		query += ` AND code = $1`
		args = append(args, code)
	}
	query += ` ORDER BY sort, id LIMIT 1`
	var id uint64
	err := tx.QueryRowContext(ctx, query, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) && len(args) > 0 {
		// The requested plan is gone or disabled: fall back to the default plan
		// so a signup is not lost to a stale plan code.
		err = tx.QueryRowContext(ctx, `
SELECT id FROM sys_plan WHERE enabled = TRUE ORDER BY sort, id LIMIT 1`).Scan(&id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		// The platform has no active plan yet (a fresh database before the seed
		// runs). The tenant exists; billing starts when a plan is applied.
		return 0, nil
	}
	return id, err
}

// provisionSubscription opens the tenant's subscription and materialises the
// plan's quota rows. Quotas come from the live catalogue, not a snapshot: a
// catalogue edit is meant to reach existing tenants, and a new tenant has no
// history to protect.
func provisionSubscription(ctx context.Context, tx *Tx, tenantID, planID uint64, trial bool, expiresAt time.Time) error {
	if planID == 0 {
		return nil
	}
	versionID, snapshot, err := planSnapshotFor(ctx, tx, planID)
	if err != nil {
		return err
	}
	status := SubscriptionActive
	var trialEnds sql.NullTime
	var endedAt sql.NullTime
	if !expiresAt.IsZero() {
		endedAt = sql.NullTime{Time: expiresAt.UTC(), Valid: true}
	} else if trial {
		status = SubscriptionTrial
		trialEnds = sql.NullTime{Time: time.Now().Add(14 * 24 * time.Hour), Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_tenant_subscription
  (tenant_id, plan_id, status, trial_ends_at, ended_at, plan_version_id, plan_snapshot)
VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)`,
		tenantID, planID, status, trialEnds, endedAt, versionID, string(snapshot)); err != nil {
		return err
	}
	return applyPlanQuotas(ctx, sqlcstore.New(tx), tenantID, planID)
}

// planSnapshotFor loads one plan by id and returns its version row plus the
// snapshot JSON, creating the version row when it is missing.
func planSnapshotFor(ctx context.Context, tx *Tx, planID uint64) (uint64, []byte, error) {
	var (
		code    string
		name    string
		version int
	)
	if err := tx.QueryRowContext(ctx, `
SELECT code, name, version FROM sys_plan WHERE id = $1`, planID).Scan(&code, &name, &version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil, ErrNotFound
		}
		return 0, nil, err
	}
	snapshot, err := buildPlanSnapshot(ctx, tx, planID, code, name, version)
	if err != nil {
		return 0, nil, err
	}
	var versionID uint64
	err = tx.QueryRowContext(ctx, `
INSERT INTO sys_plan_version (plan_id, version, snapshot)
VALUES ($1, $2, $3::jsonb)
ON CONFLICT (plan_id, version) DO NOTHING
RETURNING id`, planID, version, string(snapshot)).Scan(&versionID)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `
SELECT id FROM sys_plan_version WHERE plan_id = $1 AND version = $2`, planID, version).Scan(&versionID)
	}
	if err != nil {
		return 0, nil, err
	}
	return versionID, snapshot, nil
}

// buildPlanSnapshot freezes the plan and its entitlements into JSON.
func buildPlanSnapshot(ctx context.Context, tx *Tx, planID uint64, code, name string, version int) ([]byte, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT entitlement_key, entitlement_value FROM sys_plan_entitlement
WHERE plan_id = $1 ORDER BY entitlement_key`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entitlements := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		entitlements[key] = value
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(planSnapshot{
		PlanID: planID, Code: code, Name: name, Version: version, Entitlements: entitlements,
	})
}

// planSnapshot is the frozen view of a plan that a subscription was sold at.
// Changing the plan later must not change what an existing subscriber is
// entitled to, which is why the snapshot is copied onto the subscription.
type planSnapshot struct {
	PlanID       uint64            `json:"planId"`
	Code         string            `json:"code"`
	Name         string            `json:"name"`
	Version      int               `json:"version"`
	Entitlements map[string]string `json:"entitlements"`
}

// applySnapshotQuotas copies quota.* entitlements from the snapshot into
// sys_tenant_quota. A value that is not a non-negative integer is skipped.
func applySnapshotQuotas(ctx context.Context, tx *Tx, tenantID uint64, snapshot []byte) error {
	var parsed planSnapshot
	if err := json.Unmarshal(snapshot, &parsed); err != nil {
		return nil
	}
	for key, value := range parsed.Entitlements {
		quotaKey, ok := strings.CutPrefix(key, "quota.")
		if !ok || quotaKey == "" {
			continue
		}
		limit, ok := parseQuotaLimit(value)
		if !ok {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_tenant_quota (tenant_id, quota_key, limit_value, used_value)
VALUES ($1, $2, $3, 0)
ON CONFLICT (tenant_id, quota_key) DO UPDATE
SET limit_value = EXCLUDED.limit_value, updated_at = NOW()`,
			tenantID, quotaKey, limit); err != nil {
			return err
		}
	}
	return nil
}

// CreateInvite issues one invitation and returns the plaintext token. Only the
// hash is stored; the caller must show the token once.
func (r *TenantRepository) CreateInvite(ctx context.Context, in InviteInput) (Invite, string, error) {
	var (
		invite Invite
		token  string
	)
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var err error
		invite, token, err = createInviteTx(ctx, tx, in)
		return err
	})
	if err != nil {
		return Invite{}, "", err
	}
	return invite, token, nil
}

// createInviteTx inserts one invite inside an open platform transaction.
// An empty email issues an anonymous invite: any signed-in account may accept
// it (registration, which needs an address, is refused). A non-empty address
// is checked against the accepting account so a forwarded link is not enough.
func createInviteTx(ctx context.Context, tx *Tx, in InviteInput) (Invite, string, error) {
	token, err := newInviteToken()
	if err != nil {
		return Invite{}, "", err
	}
	email := strings.TrimSpace(in.Email)
	ttl := in.TTL
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	var invite Invite
	// Reject when the address already belongs to a member of this tenant.
	var alreadyMember bool
	if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1
  FROM sys_user u
  INNER JOIN sys_tenant_member m ON m.user_id = u.id AND m.tenant_id = $1
  WHERE lower(u.email) = lower($2) AND u.deleted_at IS NULL
)`, in.TenantID, email).Scan(&alreadyMember); err != nil {
		return Invite{}, "", err
	}
	if alreadyMember {
		return Invite{}, "", ErrAlreadyMember
	}
	// Re-inviting the same address replaces the previous link instead of
	// leaving two valid tokens for one seat.
	if _, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_invite SET status = 'revoked', updated_by = $3
WHERE tenant_id = $1 AND lower(email) = lower($2) AND status = 'pending' AND $2 <> ''`,
		in.TenantID, email, in.InvitedBy); err != nil {
		return Invite{}, "", err
	}
	var department sql.NullInt64
	if in.DepartmentID != nil {
		department = sql.NullInt64{Int64: int64(*in.DepartmentID), Valid: true}
	}
	// Invites are written on the platform pool (RLS bypass), so every status
	// check must pin tenant_id itself. A disabled or foreign reference must
	// not become a pending invite payload the acceptor would inherit later.
	if in.DepartmentID != nil && *in.DepartmentID > 0 {
		if err := assertInviteDepartmentEnabled(ctx, tx, in.TenantID, *in.DepartmentID); err != nil {
			return Invite{}, "", err
		}
	}
	admin := in.TenantAdmin
	roleIDs := in.RoleIDs
	if admin {
		adminRoleID, roleErr := tenantAdminRoleID(ctx, tx, in.TenantID)
		if roleErr != nil {
			return Invite{}, "", roleErr
		}
		roleIDs = withTenantAdminRoleID(roleIDs, adminRoleID)
	}
	for _, roleID := range roleIDs {
		if roleID <= 0 {
			continue
		}
		if err := assertInviteRoleEnabled(ctx, tx, in.TenantID, uint64(roleID)); err != nil {
			return Invite{}, "", err
		}
	}
	for _, positionID := range in.PositionIDs {
		if positionID <= 0 {
			continue
		}
		if err := assertInvitePositionEnabled(ctx, tx, in.TenantID, uint64(positionID)); err != nil {
			return Invite{}, "", err
		}
	}
	var invitedUser sql.NullInt64
	err = tx.QueryRowContext(ctx, `
INSERT INTO sys_tenant_invite
  (tenant_id, email, invited_user_id, role_ids, department_id, position_ids, is_tenant_admin, token_hash, status, invited_by, expires_at,
   created_by, updated_by)
VALUES ($1, $2, $3, $4::bigint[], $5, $6::bigint[], $7, $8, 'pending', $9, $10, $9, $9)
RETURNING id, tenant_id, email, COALESCE(invited_user_id, 0), role_ids, department_id, position_ids, is_tenant_admin, status,
          invited_by, expires_at, accepted_by, accepted_at, created_at`,
		in.TenantID, email, invitedUser, pq.Array(int64Array(roleIDs)), department, pq.Array(int64Array(in.PositionIDs)), admin,
		HashInviteToken(token), in.InvitedBy, time.Now().Add(ttl)).
		Scan(&invite.ID, &invite.TenantID, &invite.Email, &invite.InvitedUserID, pq.Array(&invite.RoleIDs), &department,
			pq.Array(&invite.PositionIDs), &admin, &invite.Status, &invite.InvitedBy, &invite.ExpiresAt,
			&invite.AcceptedBy, &invite.AcceptedAt, &invite.CreatedAt)
	if err != nil {
		return Invite{}, "", wrapDuplicate(err)
	}
	invite.DepartmentID = nullInt64Ptr(department)
	invite.IsTenantAdmin = admin
	invite.HasTargetUser = invite.InvitedUserID != 0
	if invite.RoleIDs == nil {
		invite.RoleIDs = []int64{}
	}
	if invite.PositionIDs == nil {
		invite.PositionIDs = []int64{}
	}
	return invite, token, nil
}

func assertInviteDepartmentEnabled(ctx context.Context, tx *Tx, tenantID, departmentID uint64) error {
	var enabled bool
	err := tx.QueryRowContext(ctx, `
SELECT enabled FROM sys_department
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`,
		departmentID, tenantID).Scan(&enabled)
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

func assertInviteRoleEnabled(ctx context.Context, tx *Tx, tenantID, roleID uint64) error {
	var enabled bool
	err := tx.QueryRowContext(ctx, `
SELECT enabled FROM sys_role
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`,
		roleID, tenantID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRelationOutOfTenant
	}
	if err != nil {
		return err
	}
	if !enabled {
		return fmt.Errorf("%w: role %d", ErrRoleDisabled, roleID)
	}
	return nil
}

func assertInvitePositionEnabled(ctx context.Context, tx *Tx, tenantID, positionID uint64) error {
	var enabled bool
	err := tx.QueryRowContext(ctx, `
SELECT enabled FROM sys_position
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`,
		positionID, tenantID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRelationOutOfTenant
	}
	if err != nil {
		return err
	}
	if !enabled {
		return fmt.Errorf("%w: position %d", ErrPositionDisabled, positionID)
	}
	return nil
}

// assertInviteRefsEnabled re-checks ids chosen when the invite was created.
// Acceptance is a new assignment: a role, department or position disabled while
// the link was pending must not follow the account into the tenant. Acceptance
// runs on the platform pool, so every query pins tenant_id itself.
func assertInviteRefsEnabled(ctx context.Context, tx *Tx, invite Invite) error {
	var enabled bool
	if invite.DepartmentID != nil && *invite.DepartmentID > 0 {
		if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM sys_department
  WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL AND enabled = TRUE
)`, *invite.DepartmentID, invite.TenantID).Scan(&enabled); err != nil {
			return err
		}
		if !enabled {
			return ErrInviteInvalid
		}
	}
	for _, roleID := range invite.RoleIDs {
		if roleID <= 0 {
			continue
		}
		if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM sys_role
  WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL AND enabled = TRUE
)`, roleID, invite.TenantID).Scan(&enabled); err != nil {
			return err
		}
		if !enabled {
			return ErrInviteInvalid
		}
	}
	for _, positionID := range invite.PositionIDs {
		if positionID <= 0 {
			continue
		}
		if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM sys_position
  WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL AND enabled = TRUE
)`, positionID, invite.TenantID).Scan(&enabled); err != nil {
			return err
		}
		if !enabled {
			return ErrInviteInvalid
		}
	}
	return nil
}

// InviteListFilter narrows the invitation audit list.
type InviteListFilter struct {
	Page     int
	PageSize int
	// Status is one of pending/accepted/revoked/expired; empty means all.
	Status string
	// Keyword matches the invited email.
	Keyword string
}

// ListInvites returns one page of a tenant's invitations, newest first, with
// role/department/position names resolved. Settled invitations older than the
// retention window are purged first so the audit list does not grow forever.
func (r *TenantRepository) ListInvites(ctx context.Context, tenantID uint64, filter InviteListFilter) ([]Invite, int64, error) {
	page, pageSize := filter.Page, filter.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	var (
		items []Invite
		total int64
	)
	err := r.sessionTx(ctx, func(ctx context.Context, tx *Tx) error {
		if _, err := tx.ExecContext(ctx, `
DELETE FROM sys_tenant_invite
WHERE tenant_id = $1
  AND created_at < NOW() - INTERVAL '90 days'
  AND status IN ('expired', 'revoked', 'accepted')`, tenantID); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM sys_tenant_invite i
WHERE i.tenant_id = $1
  AND ($2 = '' OR i.status = $2)
  AND ($3 = '' OR i.email ILIKE '%' || $3 || '%')`,
			tenantID, filter.Status, filter.Keyword).Scan(&total); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `
SELECT i.id, i.tenant_id, i.email, COALESCE(i.invited_user_id, 0), i.role_ids, i.department_id, i.position_ids, i.is_tenant_admin,
       i.status, i.invited_by, i.expires_at, i.accepted_by, i.accepted_at, i.created_at,
       i.delivery_status, i.delivered_at, i.delivery_error,
       COALESCE((SELECT string_agg(r.name, ',' ORDER BY r.code) FROM sys_role r
                 WHERE r.id = ANY(i.role_ids) AND r.tenant_id = i.tenant_id AND r.deleted_at IS NULL), '') AS role_names,
       COALESCE((SELECT d.name FROM sys_department d
                 WHERE d.id = i.department_id AND d.tenant_id = i.tenant_id AND d.deleted_at IS NULL LIMIT 1), '') AS department_name,
       COALESCE((SELECT string_agg(p.name, ',' ORDER BY p.code) FROM sys_position p
                 WHERE p.id = ANY(i.position_ids) AND p.tenant_id = i.tenant_id AND p.deleted_at IS NULL), '') AS position_names
FROM sys_tenant_invite i
WHERE i.tenant_id = $1
  AND ($2 = '' OR i.status = $2)
  AND ($3 = '' OR i.email ILIKE '%' || $3 || '%')
ORDER BY i.id DESC
LIMIT $4 OFFSET $5`, tenantID, filter.Status, filter.Keyword, pageSize, (page-1)*pageSize)
		if err != nil {
			return err
		}
		defer rows.Close()
		items = make([]Invite, 0, pageSize)
		for rows.Next() {
			invite, err := scanInviteWithNames(rows)
			if err != nil {
				return err
			}
			items = append(items, invite)
		}
		return rows.Err()
	})
	return items, total, err
}

// MarkInviteDelivery records the outcome of the async invite email send. It
// never touches the invite's own status: a delivery failure must not turn a
// valid invitation invalid.
func (r *TenantRepository) MarkInviteDelivery(ctx context.Context, inviteID uint64, status, sendErr string) error {
	errMsg := strings.TrimSpace(sendErr)
	if len(errMsg) > 500 {
		errMsg = errMsg[:500]
	}
	return r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_invite
SET delivery_status = $2,
    delivered_at = CASE WHEN $2 = $3 THEN NOW() ELSE delivered_at END,
    delivery_error = $4
WHERE id = $1`, inviteID, status, InviteMailSent, errMsg)
		return err
	})
}

// RevokeInvite invalidates a pending invitation.
func (r *TenantRepository) RevokeInvite(ctx context.Context, tenantID, inviteID uint64) error {
	var affected int64
	err := r.sessionTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_invite SET status = 'revoked', updated_by = $3
WHERE id = $1 AND tenant_id = $2 AND status = 'pending'`, inviteID, tenantID, actorID(ctx))
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		return err
	})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// InviteByToken resolves an invitation link. It runs on the platform identity:
// the visitor is not a member yet, so no tenant session can be opened.
func (r *TenantRepository) InviteByToken(ctx context.Context, token string) (Invite, error) {
	var invite Invite
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		row := tx.QueryRowContext(ctx, `
SELECT i.id, i.tenant_id, t.name, i.email, COALESCE(i.invited_user_id, 0), i.role_ids, i.department_id, i.position_ids, i.is_tenant_admin,
       i.status, i.invited_by, i.expires_at, i.accepted_by, i.accepted_at, i.created_at
FROM sys_tenant_invite i
INNER JOIN sys_tenant t ON t.id = i.tenant_id
WHERE i.token_hash = $1`, HashInviteToken(token))
		var err error
		invite, err = scanInviteWithTenant(row)
		return err
	})
	return invite, err
}

// InviteNames resolves the display facts an invite landing page shows: who
// sent it, which roles the guest would get, and the target department. All
// lookups filter by the invite's tenant explicitly because this runs on the
// platform connection (the visitor has no session). A missing row yields an
// empty string rather than an error: the landing page degrades gracefully.
func (r *TenantRepository) InviteNames(ctx context.Context, invite Invite) (inviter string, roles []string, department string, err error) {
	err = r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		_ = tx.QueryRowContext(ctx, `
SELECT COALESCE(NULLIF(u.nickname, ''), u.username)
FROM sys_user u
WHERE u.id = $1 AND u.deleted_at IS NULL`, invite.InvitedBy).Scan(&inviter)

		roleIDs := make([]int64, 0, len(invite.RoleIDs))
		roleIDs = append(roleIDs, invite.RoleIDs...)
		rows, qErr := tx.QueryContext(ctx, `
SELECT name FROM sys_role
WHERE tenant_id = $1 AND id = ANY($2) AND deleted_at IS NULL
ORDER BY sort, id`, invite.TenantID, pq.Array(roleIDs))
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		roles = make([]string, 0, len(roleIDs))
		for rows.Next() {
			var name string
			if sErr := rows.Scan(&name); sErr != nil {
				return sErr
			}
			roles = append(roles, name)
		}
		if qErr := rows.Err(); qErr != nil {
			return qErr
		}

		if invite.DepartmentID != nil && *invite.DepartmentID != 0 {
			_ = tx.QueryRowContext(ctx, `
SELECT name FROM sys_department
WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL`,
				invite.TenantID, *invite.DepartmentID).Scan(&department)
		}
		return nil
	})
	return inviter, roles, department, err
}

// departmentIfEnabled returns the invite's department, or nil when the
// department was disabled (or vanished) after the invite was issued: accepting
// an invite must not create a NEW association with a disabled department.
// The tenant_id filter is explicit because acceptance runs on the platform
// transaction, outside row-level security.
func departmentIfEnabled(ctx context.Context, tx *Tx, tenantID uint64, departmentID *uint64) (*uint64, error) {
	if departmentID == nil || *departmentID == 0 {
		return departmentID, nil
	}
	var enabled bool
	err := tx.QueryRowContext(ctx, `
SELECT enabled FROM sys_department
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`, int64(*departmentID), tenantID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, nil
	}
	return departmentID, nil
}

// AcceptInvite turns a pending invitation into a membership for userID.
//
// It is idempotent: accepting twice (a double-clicked link, a retried request)
// returns the same invite instead of failing, and an account that is already a
// member is not charged a second seat.
func (r *TenantRepository) AcceptInvite(ctx context.Context, token string, userID uint64, userEmail string) (Invite, error) {
	var invite Invite
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		row := tx.QueryRowContext(ctx, `
SELECT i.id, i.tenant_id, t.name, i.email, COALESCE(i.invited_user_id, 0), i.role_ids, i.department_id, i.position_ids, i.is_tenant_admin,
       i.status, i.invited_by, i.expires_at, i.accepted_by, i.accepted_at, i.created_at
FROM sys_tenant_invite i
INNER JOIN sys_tenant t ON t.id = i.tenant_id
WHERE i.token_hash = $1
FOR UPDATE OF i`, HashInviteToken(token))
		var err error
		invite, err = scanInviteWithTenant(row)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if invite.Status == InviteAccepted {
			// A retry after a successful accept: make sure the caller really
			// owns the membership before confirming anything.
			if invite.AcceptedBy != nil && *invite.AcceptedBy != userID {
				return ErrInviteInvalid
			}
			return nil
		}
		if invite.Status != InvitePending || !invite.ExpiresAt.After(time.Now()) {
			return ErrInviteInvalid
		}
		// The invite may have waited for weeks. Re-check the picker-backed
		// refs so a role, department or position disabled in the meantime is
		// not granted at acceptance time.
		if err := assertInviteRefsEnabled(ctx, tx, invite); err != nil {
			return err
		}
		if invite.InvitedUserID != 0 && invite.InvitedUserID != userID {
			return ErrInviteUserMismatch
		}
		// Email invites require an exact address match (empty account email fails).
		if invite.Email != "" && (userEmail == "" || !strings.EqualFold(invite.Email, userEmail)) {
			return ErrInviteEmailMismatch
		}
		// Re-check membership: the seat is only consumed for a new member.
		var member bool
		if err := tx.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM sys_tenant_member WHERE tenant_id = $1 AND user_id = $2
)`, invite.TenantID, userID).Scan(&member); err != nil {
			return err
		}
		if !member {
			if err := consumeSeat(ctx, tx, invite.TenantID); err != nil {
				return err
			}
			admin := invite.IsTenantAdmin
			department, deptErr := departmentIfEnabled(ctx, tx, invite.TenantID, invite.DepartmentID)
			if deptErr != nil {
				return deptErr
			}
			if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_tenant_member (tenant_id, user_id, department_id, is_tenant_admin, enabled,
  created_by, updated_by)
VALUES ($1, $2, $3, $4, TRUE, $5, $5)`,
				invite.TenantID, userID, nullableUint64(department), admin, userID); err != nil {
				return err
			}
			for _, roleID := range invite.RoleIDs {
				if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
SELECT $1, $2, id, $4 FROM sys_role
WHERE id = $3 AND tenant_id = $1 AND deleted_at IS NULL AND enabled = TRUE
ON CONFLICT (user_id, role_id) DO NOTHING`,
					invite.TenantID, userID, roleID, userID); err != nil {
					return err
				}
			}
			if admin {
				if err := ensureTenantAdminRole(ctx, tx, invite.TenantID, userID); err != nil {
					return err
				}
			}
			if err := applyInvitePositions(ctx, tx, invite.TenantID, userID, invite.PositionIDs); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_invite
SET status = 'accepted', accepted_by = $2, accepted_at = NOW(), updated_by = $2
WHERE id = $1 AND status = 'pending'`, invite.ID, userID); err != nil {
			return err
		}
		invite.Status = InviteAccepted
		invite.AcceptedBy = &userID
		now := time.Now()
		invite.AcceptedAt = &now
		return nil
	})
	return invite, err
}

// RegisterInviteInput creates a global account under a pending email invite and
// accepts that invite in the same transaction.
type RegisterInviteInput struct {
	Token        string
	Username     string
	PasswordHash string
	Nickname     string
}

// RegisterInviteResult is enough for the HTTP layer to mint a session already
// bound to the invite's tenant.
type RegisterInviteResult struct {
	UserID       uint64
	Username     string
	TokenVersion int64
	TenantID     uint64
	TenantName   string
}

// RegisterAndAcceptInvite creates the invitee's account (email locked to the
// invitation) and joins the tenant. Legacy user-targeted invites cannot use
// this path — those visitors must sign in as the selected account.
func (r *TenantRepository) RegisterAndAcceptInvite(ctx context.Context, in RegisterInviteInput) (RegisterInviteResult, error) {
	username := strings.TrimSpace(in.Username)
	Nickname := strings.TrimSpace(in.Nickname)
	if username == "" || in.PasswordHash == "" || strings.TrimSpace(in.Token) == "" {
		return RegisterInviteResult{}, ErrNotFound
	}
	if Nickname == "" {
		Nickname = username
	}
	var out RegisterInviteResult
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		row := tx.QueryRowContext(ctx, `
SELECT i.id, i.tenant_id, t.name, i.email, COALESCE(i.invited_user_id, 0), i.role_ids, i.department_id, i.position_ids, i.is_tenant_admin,
       i.status, i.invited_by, i.expires_at, i.accepted_by, i.accepted_at, i.created_at
FROM sys_tenant_invite i
INNER JOIN sys_tenant t ON t.id = i.tenant_id
WHERE i.token_hash = $1
FOR UPDATE OF i`, HashInviteToken(in.Token))
		invite, err := scanInviteWithTenant(row)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrInviteInvalid
		}
		if err != nil {
			return err
		}
		if invite.Status != InvitePending || !invite.ExpiresAt.After(time.Now()) {
			return ErrInviteInvalid
		}
		// Same re-check as the existing-account acceptance path. The payload is
		// old enough that any of its refs may have gone stale since creation.
		if err := assertInviteRefsEnabled(ctx, tx, invite); err != nil {
			return err
		}
		email := strings.TrimSpace(invite.Email)
		if email == "" {
			return ErrInviteEmailRequired
		}
		if invite.InvitedUserID != 0 {
			return ErrInviteUserMismatch
		}
		var existingID uint64
		err = tx.QueryRowContext(ctx, `
SELECT id FROM sys_user
WHERE lower(email) = lower($1) AND deleted_at IS NULL
LIMIT 1`, email).Scan(&existingID)
		if err == nil {
			return ErrInviteEmailRegistered
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := tx.QueryRowContext(ctx, `
INSERT INTO sys_user (username, password_hash, nickname, email, enabled, must_change_password)
VALUES ($1, $2, $3, $4, TRUE, FALSE)
RETURNING id`, username, in.PasswordHash, Nickname, email).Scan(&out.UserID); err != nil {
			return wrapDuplicate(err)
		}
		out.Username = username
		out.TenantID = invite.TenantID
		out.TenantName = invite.TenantName

		if err := consumeSeat(ctx, tx, invite.TenantID); err != nil {
			return err
		}
		department, deptErr := departmentIfEnabled(ctx, tx, invite.TenantID, invite.DepartmentID)
		if deptErr != nil {
			return deptErr
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_tenant_member (tenant_id, user_id, department_id, is_tenant_admin, enabled,
  created_by, updated_by)
VALUES ($1, $2, $3, $4, TRUE, $5, $5)`,
			invite.TenantID, out.UserID, nullableUint64(department), invite.IsTenantAdmin, out.UserID); err != nil {
			return err
		}
		for _, roleID := range invite.RoleIDs {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
SELECT $1, $2, id, $4 FROM sys_role
WHERE id = $3 AND tenant_id = $1 AND deleted_at IS NULL AND enabled = TRUE
ON CONFLICT (user_id, role_id) DO NOTHING`,
				invite.TenantID, out.UserID, roleID, out.UserID); err != nil {
				return err
			}
		}
		if invite.IsTenantAdmin {
			if err := ensureTenantAdminRole(ctx, tx, invite.TenantID, out.UserID); err != nil {
				return err
			}
		}
		if err := applyInvitePositions(ctx, tx, invite.TenantID, out.UserID, invite.PositionIDs); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_invite
SET status = 'accepted', accepted_by = $2, accepted_at = NOW(), updated_by = $2
WHERE id = $1 AND status = 'pending'`, invite.ID, out.UserID); err != nil {
			return err
		}
		return nil
	})
	return out, err
}

// ExpireInvites moves pending invitations past their expiry to expired. It is
// called by the maintenance job.
func (r *TenantRepository) ExpireInvites(ctx context.Context) (int64, error) {
	var affected int64
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_invite SET status = 'expired'
WHERE status = 'pending' AND expires_at <= NOW()`)
		if err != nil {
			return err
		}
		affected, err = result.RowsAffected()
		return err
	})
	return affected, err
}

// ListMembers joins each membership with its global account and its role set.
// scope narrows the page to what the caller may administer, in the same shape
// as ListUsersFiltered: nil or All means the whole tenant, otherwise the
// caller's own record plus the members of the departments it covers. Without
// it, a manager scoped to one department would read every colleague's email
// and mobile number from the tenant's primary people page.
func (r *TenantRepository) ListMembers(ctx context.Context, tenantID uint64, scope *DataScope) ([]Member, error) {
	var items []Member
	scopeAll := scope == nil || scope.All
	var selfUserID sql.NullInt64
	var departmentIDs []int64
	if !scopeAll {
		if scope.SelfUserID != 0 {
			selfUserID = sql.NullInt64{Int64: int64(scope.SelfUserID), Valid: true}
		}
		departmentIDs = make([]int64, 0, len(scope.DepartmentIDs))
		for _, id := range scope.DepartmentIDs {
			departmentIDs = append(departmentIDs, int64(id))
		}
	}
	err := r.sessionTx(ctx, func(ctx context.Context, tx *Tx) error {
		rows, err := tx.QueryContext(ctx, `
SELECT m.user_id, u.username, u.nickname, u.email, u.mobile, u.avatar_file_id, m.department_id,
       m.is_tenant_admin, m.enabled, m.created_at,
       COALESCE((
         SELECT string_agg(r.code, ',' ORDER BY r.code)
         FROM sys_user_role ur
         INNER JOIN sys_role r ON r.id = ur.role_id AND r.deleted_at IS NULL
         WHERE ur.user_id = m.user_id AND ur.tenant_id = m.tenant_id
       ), '') AS role_codes,
       COALESCE((
         SELECT string_agg(r.name, ',' ORDER BY r.code)
         FROM sys_user_role ur
         INNER JOIN sys_role r ON r.id = ur.role_id AND r.deleted_at IS NULL
         WHERE ur.user_id = m.user_id AND ur.tenant_id = m.tenant_id
       ), '') AS role_names,
       COALESCE((
         SELECT d.name
         FROM sys_department d
         WHERE d.id = m.department_id AND d.tenant_id = m.tenant_id AND d.deleted_at IS NULL
         LIMIT 1
       ), '') AS dept_name,
       COALESCE((
         SELECT string_agg(p.name, ',' ORDER BY p.code)
         FROM sys_user_position up
         INNER JOIN sys_position p ON p.id = up.position_id AND p.deleted_at IS NULL
         WHERE up.user_id = m.user_id AND up.tenant_id = m.tenant_id
       ), '') AS post_names,
       COALESCE((
         SELECT string_agg(p.id::text, ',' ORDER BY p.code)
         FROM sys_user_position up
         INNER JOIN sys_position p ON p.id = up.position_id AND p.deleted_at IS NULL
         WHERE up.user_id = m.user_id AND up.tenant_id = m.tenant_id
       ), '') AS post_ids
FROM sys_tenant_member m
INNER JOIN sys_user u ON u.id = m.user_id AND u.deleted_at IS NULL
WHERE m.tenant_id = $1
  AND ($2::boolean
       OR ($3::bigint IS NOT NULL AND m.user_id = $3::bigint)
       OR m.department_id = ANY($4::bigint[]))
ORDER BY m.created_at DESC, m.user_id DESC`,
			tenantID, scopeAll, selfUserID, pq.Array(departmentIDs))
		if err != nil {
			return err
		}
		defer rows.Close()
		items = make([]Member, 0)
		for rows.Next() {
			var (
				item      Member
				avatar    sql.NullInt64
				dept      sql.NullInt64
				admin     bool
				roleText  string
				roleNames string
				deptName  string
				postNames string
				postIDs   string
			)
			if err := rows.Scan(&item.UserID, &item.Username, &item.Nickname, &item.Email,
				&item.Mobile, &avatar, &dept, &admin, &item.Enabled, &item.CreatedAt,
				&roleText, &roleNames, &deptName, &postNames, &postIDs); err != nil {
				return err
			}
			item.AvatarFileID = nullInt64Ptr(avatar)
			item.DepartmentID = nullInt64Ptr(dept)
			item.IsTenantAdmin = admin
			item.RoleCodes = splitCodes(roleText)
			item.RoleNames = splitCodes(roleNames)
			item.DeptName = deptName
			item.PostNames = splitCodes(postNames)
			for _, id := range splitCodes(postIDs) {
				if v, err := strconv.ParseUint(id, 10, 64); err == nil {
					item.PositionIDs = append(item.PositionIDs, int64(v))
				}
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}

// UpdateMember applies a partial membership change. Demoting or disabling the
// last active administrator is refused (ErrLastTenantAdmin), including when a
// platform super administrator is also a member: is_super_admin is a recovery
// path via platform enter, not a substitute for a tenant administrator flag.
func (r *TenantRepository) UpdateMember(ctx context.Context, tenantID, userID uint64, in MemberUpdate) error {
	return r.sessionTx(ctx, func(ctx context.Context, tx *Tx) error {
		if err := lockTenantMembership(ctx, tx, tenantID); err != nil {
			return err
		}
		if err := lockMember(ctx, tx, tenantID, userID); err != nil {
			// Only this one is the caller's fault. Anything else that comes back
			// from the writes below is an internal inconsistency and must not be
			// reported as "member not found".
			if errors.Is(err, ErrNotFound) {
				return ErrMemberNotFound
			}
			return err
		}
		var currentlyAdmin bool
		var currentDepartment sql.NullInt64
		if err := tx.QueryRowContext(ctx, `
SELECT is_tenant_admin, department_id FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID).Scan(&currentlyAdmin, &currentDepartment); err != nil {
			return err
		}
		if currentlyAdmin {
			demoting := in.IsTenantAdmin != nil && !*in.IsTenantAdmin
			disabling := in.Enabled != nil && !*in.Enabled
			if demoting || disabling {
				if err := ensureOtherAdmin(ctx, tx, tenantID, userID); err != nil {
					return err
				}
			}
		}
		if in.Enabled != nil {
			if _, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_member SET enabled = $3, updated_at = NOW(), updated_by = $4
WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID, *in.Enabled, actorID(ctx)); err != nil {
				return err
			}
			if !*in.Enabled {
				// A disabled member must lose this tenant's sessions immediately.
				// resolveTenant already blocks new requests, but without this the
				// old refresh token would revive the sessions on re-enable.
				if err := revokeTenantSessions(ctx, tx, tenantID, userID, "member disabled"); err != nil {
					return err
				}
			}
		}
		if in.IsTenantAdmin != nil {
			admin := *in.IsTenantAdmin
			if _, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_member SET is_tenant_admin = $3, updated_at = NOW(), updated_by = $4
WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID, admin, actorID(ctx)); err != nil {
				return err
			}
		}
		if in.DepartmentID != nil {
			// Department diff: keeping the current department is allowed even
			// if it was disabled since; only a CHANGED department must be
			// enabled. The old value comes from the row read above, never
			// from the client payload.
			if *in.DepartmentID > 0 &&
				(!currentDepartment.Valid || currentDepartment.Int64 != int64(*in.DepartmentID)) {
				if err := assertDepartmentEnabled(ctx, tx, *in.DepartmentID); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_member SET department_id = $3, updated_at = NOW(), updated_by = $4
WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID, *in.DepartmentID, actorID(ctx)); err != nil {
				return err
			}
		}
		if in.PositionIDs != nil {
			// Position diff: only ADDED positions must be enabled; positions
			// the member already holds may stay even if disabled since.
			oldPositionIDs, err := memberPositionIDs(ctx, tx, tenantID, userID)
			if err != nil {
				return err
			}
			added := addedIDs(int64SliceToUint64(in.PositionIDs), oldPositionIDs)
			for _, id := range added {
				enabled, statusErr := columnEnabled(ctx, tx, "sys_position", id)
				if errors.Is(statusErr, sql.ErrNoRows) {
					continue
				}
				if statusErr != nil {
					return statusErr
				}
				if !enabled {
					return fmt.Errorf("%w: position %d", ErrPositionDisabled, id)
				}
			}
			if _, err := tx.ExecContext(ctx, `
DELETE FROM sys_user_position WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID); err != nil {
				return err
			}
			if err := applyInvitePositions(ctx, tx, tenantID, userID, in.PositionIDs); err != nil {
				return err
			}
		}
		if in.RoleIDs != nil {
			// Resolve the flag that will be in effect after this write so a
			// simultaneous promote+roles (or flag-still-on strip) cannot drop
			// the built-in admin role during DELETE+INSERT.
			var admin bool
			if err := tx.QueryRowContext(ctx, `
SELECT is_tenant_admin FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID).Scan(&admin); err != nil {
				return err
			}
			if in.IsTenantAdmin != nil {
				admin = *in.IsTenantAdmin
			}
			roleIDs := append([]int64(nil), in.RoleIDs...)
			if admin {
				adminRoleID, roleErr := tenantAdminRoleID(ctx, tx, tenantID)
				if roleErr != nil {
					return roleErr
				}
				roleIDs = withTenantAdminRoleID(roleIDs, adminRoleID)
			}
			// Role diff: only ADDED roles must be enabled; roles the member
			// already holds may stay even if disabled since.
			oldRoleIDs, err := memberRoleIDs(ctx, tx, tenantID, userID)
			if err != nil {
				return err
			}
			added := addedIDs(int64SliceToUint64(roleIDs), oldRoleIDs)
			for _, id := range added {
				roleEnabled, statusErr := columnEnabled(ctx, tx, "sys_role", id)
				if errors.Is(statusErr, sql.ErrNoRows) {
					continue
				}
				if statusErr != nil {
					return statusErr
				}
				if !roleEnabled {
					return fmt.Errorf("%w: role %d", ErrRoleDisabled, id)
				}
			}
			if _, err := tx.ExecContext(ctx, `
DELETE FROM sys_user_role WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID); err != nil {
				return err
			}
			for _, roleID := range roleIDs {
				if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_user_role (tenant_id, user_id, role_id, created_by)
SELECT $1, $2, id, $4 FROM sys_role
WHERE id = $3 AND tenant_id = $1 AND deleted_at IS NULL
ON CONFLICT (user_id, role_id) DO NOTHING`, tenantID, userID, roleID, actorID(ctx)); err != nil {
					return err
				}
			}
		}
		// Flag and role stay coupled: admins always keep tenant_admin (even if
		// roleIds omitted it); non-admins never keep it after demotion.
		var admin bool
		if err := tx.QueryRowContext(ctx, `
SELECT is_tenant_admin FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID).Scan(&admin); err != nil {
			return err
		}
		return syncTenantAdminRoleGrant(ctx, tx, tenantID, userID, admin)
	})
}

// RemoveMember drops the membership (and its tenant-scoped role/position
// grants) and releases the seat. The global account survives: it may belong to
// other tenants, and the person may be invited again later.
//
// Sessions are scoped to this tenant only: refresh tokens issued for this
// tenant are revoked, but token_version is left alone so memberships in other
// tenants keep working. Access tokens that still claim this tenant fail in
// resolveTenant; a later refresh re-derives another membership (or zero).
func (r *TenantRepository) RemoveMember(ctx context.Context, tenantID, userID uint64) error {
	return r.sessionTx(ctx, func(ctx context.Context, tx *Tx) error {
		return removeMemberTx(ctx, tx, tenantID, userID)
	})
}

// removeMemberTx performs the tenant-scoped half of unbinding an account: it
// drops the tenant's grants, deletes the membership, releases the seat,
// revokes this tenant's refresh sessions, and kills any pending invitation
// still addressed to the account so the removal cannot be undone with an old
// link. The global sys_user row is left alone.
//
// Unbinding the last active administrator is refused (ErrLastTenantAdmin). A
// platform super administrator in the tenant does not count as a substitute:
// the tenant must keep at least one is_tenant_admin row. The advisory lock
// serialises membership mutations for one tenant.
func removeMemberTx(ctx context.Context, tx *Tx, tenantID, userID uint64) error {
	if err := lockTenantMembership(ctx, tx, tenantID); err != nil {
		return err
	}
	if err := lockMember(ctx, tx, tenantID, userID); err != nil {
		return err
	}
	var admin bool
	if err := tx.QueryRowContext(ctx, `
SELECT is_tenant_admin FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID).Scan(&admin); err != nil {
		return err
	}
	if admin {
		if err := ensureOtherAdmin(ctx, tx, tenantID, userID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM sys_user_role WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM sys_user_position WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `
DELETE FROM sys_tenant_member WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_quota
SET used_value = GREATEST(used_value - 1, 0), updated_at = NOW()
WHERE tenant_id = $1 AND quota_key = 'seats'`, tenantID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE sys_tenant_invite SET status = 'revoked', updated_by = $3
WHERE tenant_id = $1 AND status = 'pending'
  AND (invited_user_id = $2
       OR (email <> '' AND lower(email) = (SELECT lower(email) FROM sys_user WHERE id = $2)))`,
		tenantID, userID, actorID(ctx)); err != nil {
		return err
	}
	// Tenant inbox data belongs to the membership, not the global account. Drop
	// it so a later re-invite starts clean instead of resurrecting old unread
	// items, read receipts and channel preferences.
	// sys_user_notify_pref was retired with the external notification channel
	// plugin (migrations/033) and must not be listed here: the DELETE would
	// fail on "relation does not exist" and roll back every unbind.
	for _, table := range []string{"sys_notification", "sys_notice_read"} {
		if _, err := tx.ExecContext(ctx, `
DELETE FROM `+table+` WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID); err != nil {
			return err
		}
	}
	return revokeTenantSessions(ctx, tx, tenantID, userID, "member removed")
}

// revokeTenantSessions revokes the account's refresh tokens for one tenant
// without touching its sessions in other tenants.
func revokeTenantSessions(ctx context.Context, tx *Tx, tenantID, userID uint64, reason string) error {
	_, err := tx.ExecContext(ctx, `
UPDATE sys_refresh_token
SET revoked_at = COALESCE(revoked_at, NOW()),
    revoke_reason = CASE WHEN revoked_at IS NULL THEN $3 ELSE revoke_reason END
WHERE user_id = $1 AND tenant_id = $2 AND revoked_at IS NULL`, userID, tenantID, reason)
	return err
}

// lockTenantMembership serialises membership mutations for one tenant until the
// transaction ends. The key is the tenant id, so removals and demotions of
// different members in the same tenant queue behind each other and the
// last-admin check stays valid.
func lockTenantMembership(ctx context.Context, tx *Tx, tenantID uint64) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(tenantID))
	return err
}

func lockMember(ctx context.Context, tx *Tx, tenantID, userID uint64) error {
	var id uint64
	err := tx.QueryRowContext(ctx, `
SELECT user_id FROM sys_tenant_member
WHERE tenant_id = $1 AND user_id = $2 FOR UPDATE`, tenantID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// ensureOtherAdmin fails when userID is the tenant's only active administrator.
// A membership row is not enough: the account behind it must still be able to
// sign in, otherwise the tenant could be left with administrators nobody can
// use.
func ensureOtherAdmin(ctx context.Context, tx *Tx, tenantID, userID uint64) error {
	var others int
	if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM sys_tenant_member m
INNER JOIN sys_user u ON u.id = m.user_id AND u.deleted_at IS NULL AND u.enabled = TRUE
WHERE m.tenant_id = $1 AND m.user_id <> $2 AND m.enabled = TRUE AND m.is_tenant_admin = TRUE`,
		tenantID, userID).Scan(&others); err != nil {
		return err
	}
	if others == 0 {
		return ErrLastTenantAdmin
	}
	return nil
}

// guardLastTenantAdmin applies the last-administrator rule to global account
// changes made from the users page (disable). sys_user.enabled = FALSE takes
// effect in every tenant at once, so the floor is checked across ALL of the
// account's administrator memberships, not just the caller's tenant:
// disabling a shared account must never leave any tenant without an active
// is_tenant_admin. The platform view (tenant 0) uses the same floor: a super
// administrator who needs to disable a sole admin must first ensure another
// is_tenant_admin exists (platform enter / invite), not silently strand the
// workspace.
//
// The scan runs with app.rls_bypass=true for the duration of the check only.
// A plain tenant session would hide other memberships under RLS and the
// floor would only protect the caller's tenant — the exact hole this guard
// exists to close. Bypass is restored before return so later writes in the
// caller's transaction stay tenant-scoped.
func guardLastTenantAdmin(ctx context.Context, tx *Tx, tenantID, userID uint64) error {
	// The floor only guards the active -> disabled transition. If the account
	// is already disabled the tenants behind it are already stranded and
	// refusing profile edits or a repeated disable would just get in the way
	// of fixing the situation.
	var enabled bool
	if err := tx.QueryRowContext(ctx, `
SELECT enabled FROM sys_user WHERE id = $1 AND deleted_at IS NULL`, userID).Scan(&enabled); err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.rls_bypass', $1, true)`, "true"); err != nil {
		return err
	}
	defer func() {
		_, _ = tx.ExecContext(ctx, `SELECT set_config('app.rls_bypass', $1, true)`, "false")
	}()

	// Lock every tenancy where the account is an active administrator (plus
	// the caller's tenant when it is a real tenancy) so a concurrent demote
	// elsewhere cannot race past the stranded check. Ordered by tenant_id to
	// avoid deadlock. tenant 0 is the platform view, not a membership key.
	rows, err := tx.QueryContext(ctx, `
SELECT tenant_id FROM sys_tenant_member
WHERE user_id = $1 AND enabled = TRUE AND is_tenant_admin = TRUE
ORDER BY tenant_id`, userID)
	if err != nil {
		return err
	}
	var adminTenants []uint64
	for rows.Next() {
		var id uint64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		adminTenants = append(adminTenants, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	seen := make(map[uint64]struct{}, len(adminTenants)+1)
	for _, id := range adminTenants {
		seen[id] = struct{}{}
		if err := lockTenantMembership(ctx, tx, id); err != nil {
			return err
		}
	}
	if tenantID != 0 {
		if _, ok := seen[tenantID]; !ok {
			if err := lockTenantMembership(ctx, tx, tenantID); err != nil {
				return err
			}
		}
	}

	var stranded int
	if err := tx.QueryRowContext(ctx, `
SELECT COUNT(*) FROM sys_tenant_member m
WHERE m.user_id = $1 AND m.enabled = TRUE AND m.is_tenant_admin = TRUE
  AND NOT EXISTS (
    SELECT 1 FROM sys_tenant_member m2
    INNER JOIN sys_user u2 ON u2.id = m2.user_id
         AND u2.deleted_at IS NULL AND u2.enabled = TRUE
    WHERE m2.tenant_id = m.tenant_id AND m2.user_id <> m.user_id
      AND m2.enabled = TRUE AND m2.is_tenant_admin = TRUE
  )`, userID).Scan(&stranded); err != nil {
		return err
	}
	if stranded > 0 {
		return ErrLastTenantAdmin
	}
	return nil
}

// consumeSeat takes one seat when the tenant meters seats.
func consumeSeat(ctx context.Context, tx *Tx, tenantID uint64) error {
	var (
		used  uint64
		limit uint64
	)
	err := tx.QueryRowContext(ctx, `
SELECT used_value, limit_value FROM sys_tenant_quota
WHERE tenant_id = $1 AND quota_key = 'seats' FOR UPDATE`, tenantID).Scan(&used, &limit)
	if errors.Is(err, sql.ErrNoRows) {
		// No seats quota: the plan does not limit members.
		return nil
	}
	if err != nil {
		return err
	}
	if limit != 0 && used >= limit {
		return ErrQuotaExceeded
	}
	_, err = tx.ExecContext(ctx, `
UPDATE sys_tenant_quota SET used_value = used_value + 1, updated_at = NOW()
WHERE tenant_id = $1 AND quota_key = 'seats'`, tenantID)
	return err
}

// ---------------------------------------------------------------------------
// Usage metering
// ---------------------------------------------------------------------------

// AddUsage increments a usage counter and returns the new value. It runs in the
// caller's tenant session, so RLS keeps a tenant from writing another's counter.
func (r *TenantRepository) AddUsage(ctx context.Context, tenantID uint64, quotaKey, periodKey string, amount uint64) (uint64, error) {
	if tenantID == 0 || quotaKey == "" || periodKey == "" {
		return 0, ErrNotFound
	}
	var used uint64
	err := r.sessionTx(ctx, func(ctx context.Context, tx *Tx) error {
		return tx.QueryRowContext(ctx, `
INSERT INTO sys_usage_counter (tenant_id, quota_key, period_key, used_value)
VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id, quota_key, period_key) DO UPDATE
SET used_value = sys_usage_counter.used_value + EXCLUDED.used_value,
    updated_at = NOW()
RETURNING used_value`, tenantID, quotaKey, periodKey, amount).Scan(&used)
	})
	return used, err
}

// Usage returns one counter. sql.ErrNoRows means it was never incremented.
func (r *TenantRepository) Usage(ctx context.Context, tenantID uint64, quotaKey, periodKey string) (uint64, error) {
	var used uint64
	err := r.sessionTx(ctx, func(ctx context.Context, tx *Tx) error {
		return tx.QueryRowContext(ctx, `
SELECT used_value FROM sys_usage_counter
WHERE tenant_id = $1 AND quota_key = $2 AND period_key = $3`,
			tenantID, quotaKey, periodKey).Scan(&used)
	})
	return used, err
}

// QuotaLimit returns the configured limit for a quota key. found is false when
// the tenant has no such quota row, which means "unlimited".
func (r *TenantRepository) QuotaLimit(ctx context.Context, tenantID uint64, quotaKey string) (uint64, bool, error) {
	var limit uint64
	found := false
	err := r.sessionTx(ctx, func(ctx context.Context, tx *Tx) error {
		err := tx.QueryRowContext(ctx, `
SELECT limit_value FROM sys_tenant_quota WHERE tenant_id = $1 AND quota_key = $2`,
			tenantID, quotaKey).Scan(&limit)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	return limit, found, err
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newInviteToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate invite token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// HashInviteToken is the only form of the token that is stored.
func HashInviteToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

func int64Array(values []int64) []int64 {
	if values == nil {
		return []int64{}
	}
	return values
}

func splitCodes(value string) []string {
	if strings.TrimSpace(value) == "" {
		return []string{}
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func nullableUint64(v *uint64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*v), Valid: true}
}

func nullUint64(v uint64) sql.NullInt64 {
	if v == 0 {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(v), Valid: true}
}

func scanInvite(scanner interface{ Scan(...any) error }) (Invite, error) {
	var (
		item Invite
		dept sql.NullInt64
		adm  bool
	)
	err := scanner.Scan(&item.ID, &item.TenantID, &item.Email, &item.InvitedUserID, pq.Array(&item.RoleIDs), &dept,
		pq.Array(&item.PositionIDs), &adm, &item.Status, &item.InvitedBy, &item.ExpiresAt, &item.AcceptedBy,
		&item.AcceptedAt, &item.CreatedAt)
	if err != nil {
		return Invite{}, err
	}
	item.DepartmentID = nullInt64Ptr(dept)
	item.IsTenantAdmin = adm
	item.HasTargetUser = item.InvitedUserID != 0
	if item.RoleIDs == nil {
		item.RoleIDs = []int64{}
	}
	if item.PositionIDs == nil {
		item.PositionIDs = []int64{}
	}
	return item, nil
}

func scanInviteWithTenant(scanner interface{ Scan(...any) error }) (Invite, error) {
	var (
		item     Invite
		dept     sql.NullInt64
		adm      bool
		accepted sql.NullInt64
		at       sql.NullTime
	)
	err := scanner.Scan(&item.ID, &item.TenantID, &item.TenantName, &item.Email, &item.InvitedUserID, pq.Array(&item.RoleIDs),
		&dept, pq.Array(&item.PositionIDs), &adm, &item.Status, &item.InvitedBy, &item.ExpiresAt, &accepted, &at, &item.CreatedAt)
	if err != nil {
		return Invite{}, err
	}
	item.DepartmentID = nullInt64Ptr(dept)
	item.AcceptedBy = nullInt64Ptr(accepted)
	item.AcceptedAt = nullTimePtr(at)
	item.IsTenantAdmin = adm
	item.HasTargetUser = item.InvitedUserID != 0
	if item.RoleIDs == nil {
		item.RoleIDs = []int64{}
	}
	if item.PositionIDs == nil {
		item.PositionIDs = []int64{}
	}
	return item, nil
}

// scanInviteWithNames reads the audit list row: the delivery columns followed
// by the resolved role/department/position names.
func scanInviteWithNames(scanner interface{ Scan(...any) error }) (Invite, error) {
	var (
		item      Invite
		dept      sql.NullInt64
		adm       bool
		accepted  sql.NullInt64
		at        sql.NullTime
		at2       sql.NullTime
		roleText  string
		deptName  string
		postNames string
	)
	err := scanner.Scan(&item.ID, &item.TenantID, &item.Email, &item.InvitedUserID, pq.Array(&item.RoleIDs),
		&dept, pq.Array(&item.PositionIDs), &adm, &item.Status, &item.InvitedBy, &item.ExpiresAt, &accepted, &at, &item.CreatedAt,
		&item.DeliveryStatus, &at2, &item.DeliveryError,
		&roleText, &deptName, &postNames)
	if err != nil {
		return Invite{}, err
	}
	item.DepartmentID = nullInt64Ptr(dept)
	item.AcceptedBy = nullInt64Ptr(accepted)
	item.AcceptedAt = nullTimePtr(at)
	item.DeliveredAt = nullTimePtr(at2)
	item.IsTenantAdmin = adm
	item.HasTargetUser = item.InvitedUserID != 0
	item.RoleNames = splitCodes(roleText)
	item.DepartmentName = deptName
	item.PositionNames = splitCodes(postNames)
	if item.RoleIDs == nil {
		item.RoleIDs = []int64{}
	}
	if item.PositionIDs == nil {
		item.PositionIDs = []int64{}
	}
	return item, nil
}

// scanInviteWithDelivery reads the ListInvites row shape: the base columns
// plus delivery tracking.
func scanInviteWithDelivery(scanner interface{ Scan(...any) error }) (Invite, error) {
	var (
		item     Invite
		dept     sql.NullInt64
		adm      bool
		accepted sql.NullInt64
		at       sql.NullTime
		at2      sql.NullTime
	)
	err := scanner.Scan(&item.ID, &item.TenantID, &item.Email, &item.InvitedUserID, pq.Array(&item.RoleIDs),
		&dept, pq.Array(&item.PositionIDs), &adm, &item.Status, &item.InvitedBy, &item.ExpiresAt, &accepted, &at, &item.CreatedAt,
		&item.DeliveryStatus, &at2, &item.DeliveryError)
	if err != nil {
		return Invite{}, err
	}
	item.DepartmentID = nullInt64Ptr(dept)
	item.AcceptedBy = nullInt64Ptr(accepted)
	item.AcceptedAt = nullTimePtr(at)
	item.DeliveredAt = nullTimePtr(at2)
	item.IsTenantAdmin = adm
	item.HasTargetUser = item.InvitedUserID != 0
	if item.RoleIDs == nil {
		item.RoleIDs = []int64{}
	}
	if item.PositionIDs == nil {
		item.PositionIDs = []int64{}
	}
	return item, nil
}

// applyInvitePositions grants the invite's positions to the new member.
func applyInvitePositions(ctx context.Context, tx *Tx, tenantID, userID uint64, positionIDs []int64) error {
	for _, positionID := range positionIDs {
		if positionID <= 0 {
			continue
		}
		// enabled = TRUE: a position disabled after the invite was issued must not
		// become a new association at acceptance time; it is skipped silently.
		if _, err := tx.ExecContext(ctx, `
INSERT INTO sys_user_position (tenant_id, user_id, position_id, created_by)
SELECT $1, $2, id, $4 FROM sys_position
WHERE id = $3 AND tenant_id = $1 AND deleted_at IS NULL AND enabled = TRUE
ON CONFLICT (user_id, position_id) DO NOTHING`,
			tenantID, userID, positionID, actorID(ctx)); err != nil {
			return err
		}
	}
	return nil
}

// InviteCandidate is one global account that can be invited into a tenant.
type InviteCandidate struct {
	ID       uint64 `json:"id"`
	Username string `json:"username"`
	Nickname string `json:"nickname"`
	Email    string `json:"email"`
}

// ListInviteCandidates returns active accounts that are not yet members of the
// tenant. Keyword matches username, display name or email.
func (r *TenantRepository) ListInviteCandidates(ctx context.Context, tenantID uint64, keyword string, limit int) ([]InviteCandidate, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	keyword = strings.TrimSpace(keyword)
	var items []InviteCandidate
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		rows, err := tx.QueryContext(ctx, `
SELECT u.id, u.username, COALESCE(u.nickname, ''), COALESCE(u.email, '')
FROM sys_user u
WHERE u.deleted_at IS NULL AND u.enabled = TRUE
  AND NOT EXISTS (
    SELECT 1 FROM sys_tenant_member m
    WHERE m.tenant_id = $1 AND m.user_id = u.id
  )
  AND (
    $2 = '' OR u.username ILIKE '%' || $2 || '%'
    OR COALESCE(u.nickname, '') ILIKE '%' || $2 || '%'
    OR COALESCE(u.email, '') ILIKE '%' || $2 || '%'
  )
ORDER BY u.username
LIMIT $3`, tenantID, keyword, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		items = make([]InviteCandidate, 0)
		for rows.Next() {
			var item InviteCandidate
			if err := rows.Scan(&item.ID, &item.Username, &item.Nickname, &item.Email); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}

// NotifyInviteUser writes one in-app notification with the invite link.
// The personal inbox is listed cross-tenant by user_id, so fanning out one
// row per membership only duplicates the same invite in the drawer.
func (r *TenantRepository) NotifyInviteUser(ctx context.Context, inviteTenantID, userID, inviteID uint64, title, content string) error {
	if userID == 0 {
		return nil
	}
	bizID := strconv.FormatUint(inviteID, 10)
	return r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var existingID int64
		err := tx.QueryRowContext(ctx, `
SELECT id FROM sys_notification
WHERE user_id = $1 AND biz_type = 'tenant_invite' AND biz_id = $2
LIMIT 1`, userID, bizID).Scan(&existingID)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO sys_notification (tenant_id, user_id, channel, title, content, biz_type, biz_id)
VALUES ($1, $2, 'invite', $3, $4, 'tenant_invite', $5)`,
			inviteTenantID, userID, title, content, bizID)
		return err
	})
}
