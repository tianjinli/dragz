package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"html"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/crypto/bcrypt"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/mailtemplate"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	pkgi18n "dragz-admin/backend/internal/pkg/i18n"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/internal/validation"
)

// This file is the tenant self-service surface: signup, invitations and
// membership management. The platform staff directory lives at the bottom.

// signupPlanConfig points at the plan a new tenant starts on. Missing means
// "the lowest-sorted active plan".
const signupPlanConfig = "tenant.signup.plan"

type signupRequest struct {
	TenantName string `json:"tenantName"`
	TenantCode string `json:"tenantCode"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	Email      string `json:"email"`
	Mobile     string `json:"mobile"`
	Nickname   string `json:"Nickname"`
}

type signupStatusResponse struct {
	Enabled bool `json:"enabled"`
	// PasswordMinLength lets the form validate the same rule the server will
	// apply, instead of hardcoding a length that drifts when an operator
	// raises it in the security settings.
	PasswordMinLength int `json:"passwordMinLength"`
}

// signupStatusHandler lets the signup page hide itself when registration is
// closed, instead of showing a form that always fails.
// openRegistration is hard-coded off: an unconfigured deployment must never
// expose an open tenant-signup endpoint. Flip this constant in code (and ship a
// release) when a deployment intentionally needs self-service registration.
const openRegistration = false

func signupStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		minLength := 0
		if settings, err := ctx.Auth.LoginSecuritySettings(r.Context()); err == nil {
			minLength = settings.PasswordMinLength
		}
		ok(w, r, signupStatusResponse{Enabled: openRegistration, PasswordMinLength: minLength})
	}
}

func registerHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !openRegistration {
			fail(w, r, http.StatusForbidden, apierrors.CodeFeatureDisabled, "errors.signup_disabled")
			return
		}
		var req signupRequest
		if !decode(w, r, &req) {
			return
		}
		req.TenantName = strings.TrimSpace(req.TenantName)
		req.TenantCode = strings.TrimSpace(req.TenantCode)
		req.Username = strings.TrimSpace(req.Username)
		req.Email = strings.TrimSpace(req.Email)
		req.Mobile = strings.TrimSpace(req.Mobile)
		req.Nickname = strings.TrimSpace(req.Nickname)
		if req.TenantName == "" || utf8.RuneCountInString(req.TenantName) > 128 {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		if req.TenantCode == "" {
			req.TenantCode = deriveTenantCode(req.TenantName)
		}
		if !validTenantCode(req.TenantCode) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.tenant_code_invalid")
			return
		}
		if err := validation.ValidateUsername(req.Username); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.username_invalid")
			return
		}
		settings, err := ctx.Auth.LoginSecuritySettings(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.password_policy_load_failed")
			return
		}
		if err := validation.ValidatePassword(req.Password, req.Username, settings.PasswordMinLength); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.password_invalid")
			return
		}
		if err := validation.ValidateEmail(req.Email); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.email_invalid")
			return
		}
		if err := validation.ValidateMobile(req.Mobile); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mobile_invalid")
			return
		}
		planCode, err := ctx.Auth.ConfigValue(r.Context(), signupPlanConfig)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.password_process_failed")
			return
		}
		result, err := ctx.Tenants.SignupTenant(r.Context(), store.SignupInput{
			TenantCode: req.TenantCode, TenantName: req.TenantName,
			Username: req.Username, PasswordHash: string(hash),
			Email: req.Email, Mobile: req.Mobile, Nickname: req.Nickname,
			PlanCode: planCode,
		})
		if err != nil {
			writeSignupError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusCreated)
		ok(w, r, result)
	}
}

// writeSignupError turns a provisioning failure into a message the signup form
// can show. A duplicate is attributed to the column that actually collided.
func writeSignupError(w http.ResponseWriter, r *http.Request, err error) {
	if !errors.Is(err, store.ErrDuplicateEntry) {
		fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
		return
	}
	switch store.ConstraintName(err) {
	case "uk_user_username", "uk_user_username_live":
		fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.username_exists")
	case "uk_user_email":
		fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.invite_email_registered")
	case "uk_user_mobile":
		fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.mobile_exists")
	case "uk_tenant_code":
		fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.tenant_code_exists")
	case "uk_tenant_slug":
		fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.tenant_code_exists")
	default:
		fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.duplicate")
	}
}

// deriveTenantCode builds a code from a display name. A name with no ASCII
// letters (for example a Chinese company name) falls back to a random suffix,
// because a code has to be a URL-safe identifier.
func deriveTenantCode(name string) string {
	code := store.SlugFromCode(name)
	if len(code) >= 3 {
		return code
	}
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return "tenant"
	}
	return "tenant-" + hex.EncodeToString(buf)
}

type invitePreviewResponse struct {
	TenantName      string     `json:"tenantName"`
	Email           string     `json:"email"`
	HasTargetUser   bool       `json:"hasTargetUser"`
	EmailRegistered bool       `json:"emailRegistered"`
	Status          string     `json:"status"`
	ExpiresAt       time.Time  `json:"expiresAt"`
	AcceptedAt      *time.Time `json:"acceptedAt,omitempty"`
	// PasswordMinLength lets the invite-register form match server policy.
	PasswordMinLength int `json:"passwordMinLength"`
	// Display facts so the landing page can show the whole offer at a glance:
	// who invited, which roles the guest gets, and where they land.
	InviterName    string   `json:"inviterName"`
	RoleNames      []string `json:"roleNames"`
	DepartmentName string   `json:"departmentName"`
	IsTenantAdmin  bool     `json:"isTenantAdmin"`
}

// invitePreviewHandler resolves an invite link before the visitor has an
// account. It returns the tenant name so the page can say what is being
// joined, and nothing that would help guessing a token.
func invitePreviewHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		invite, err := ctx.Tenants.InviteByToken(r.Context(), pathvarValue(r, "token"))
		if errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.invite_invalid")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if invite.Status == store.InvitePending && !invite.ExpiresAt.After(time.Now()) {
			invite.Status = store.InviteExpired
		}
		emailRegistered := false
		if email := strings.TrimSpace(invite.Email); email != "" && ctx.Auth != nil {
			if _, findErr := ctx.Auth.FindActiveUserIDByEmail(r.Context(), email); findErr == nil {
				emailRegistered = true
			}
		}
		minLength := 0
		if settings, settingsErr := ctx.Auth.LoginSecuritySettings(r.Context()); settingsErr == nil {
			minLength = settings.PasswordMinLength
		}
		inviter, roleNames, department, namesErr := ctx.Tenants.InviteNames(r.Context(), invite)
		if namesErr != nil {
			// Display facts only: an unreadable name must not block the flow.
			inviter, roleNames, department = "", nil, ""
		}
		ok(w, r, invitePreviewResponse{
			TenantName: invite.TenantName, Email: invite.Email,
			HasTargetUser: invite.HasTargetUser, EmailRegistered: emailRegistered,
			Status: invite.Status, ExpiresAt: invite.ExpiresAt, AcceptedAt: invite.AcceptedAt,
			PasswordMinLength: minLength,
			InviterName:       inviter, RoleNames: roleNames,
			DepartmentName: department, IsTenantAdmin: invite.IsTenantAdmin,
		})
	}
}

type acceptInviteResponse struct {
	TenantID   uint64 `json:"tenantId"`
	TenantName string `json:"tenantName"`
}

type registerInviteRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	Nickname   string `json:"Nickname"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
}

// acceptInviteHandler joins the signed-in account to the invite's tenant. The
// client follows up with /api/auth/switch-tenant when the account already had
// another tenant open.
func acceptInviteHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, okUser := currentUserID(r.Context())
		if !okUser {
			fail(w, r, http.StatusUnauthorized, apierrors.CodeUnauthorized, "errors.unauthorized")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusUnauthorized, apierrors.CodeUnauthorized, "errors.unauthorized")
			return
		}
		invite, err := ctx.Tenants.AcceptInvite(r.Context(), pathvarValue(r, "token"), userID, user.Email)
		switch {
		case errors.Is(err, store.ErrInviteEmailMismatch):
			fail(w, r, http.StatusForbidden, apierrors.CodeForbidden, "errors.invite_email_mismatch")
			return
		case errors.Is(err, store.ErrInviteUserMismatch):
			fail(w, r, http.StatusForbidden, apierrors.CodeForbidden, "errors.invite_user_mismatch")
			return
		case errors.Is(err, store.ErrInviteInvalid), errors.Is(err, store.ErrNotFound):
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.invite_invalid")
			return
		case errors.Is(err, store.ErrQuotaExceeded):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.quota_exceeded")
			return
		case err != nil:
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, acceptInviteResponse{TenantID: invite.TenantID, TenantName: invite.TenantName})
	}
}

// registerInviteHandler creates an account for a pending email invite and
// returns a session already switched into that tenant.
func registerInviteHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req registerInviteRequest
		if !decode(w, r, &req) {
			return
		}
		req.Username = strings.TrimSpace(req.Username)
		req.Nickname = strings.TrimSpace(req.Nickname)
		if err := validation.ValidateUsername(req.Username); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.username_invalid")
			return
		}
		settings, err := ctx.Auth.LoginSecuritySettings(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.password_policy_load_failed")
			return
		}
		if err := validation.ValidatePassword(req.Password, req.Username, settings.PasswordMinLength); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.password_invalid")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.password_process_failed")
			return
		}
		result, err := ctx.Tenants.RegisterAndAcceptInvite(r.Context(), store.RegisterInviteInput{
			Token: pathvarValue(r, "token"), Username: req.Username,
			PasswordHash: string(hash), Nickname: req.Nickname,
		})
		switch {
		case errors.Is(err, store.ErrInviteEmailRegistered):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.invite_email_registered")
			return
		case errors.Is(err, store.ErrInviteUserMismatch):
			fail(w, r, http.StatusForbidden, apierrors.CodeForbidden, "errors.invite_user_mismatch")
			return
		case errors.Is(err, store.ErrInviteEmailRequired), errors.Is(err, store.ErrInviteInvalid), errors.Is(err, store.ErrNotFound):
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.invite_invalid")
			return
		case errors.Is(err, store.ErrQuotaExceeded):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.quota_exceeded")
			return
		case errors.Is(err, store.ErrDuplicateEntry):
			writeSignupError(w, r, err)
			return
		case err != nil:
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		pair, err := ctx.Tokens.Issue(result.UserID, result.Username, result.TokenVersion, result.TenantID, 0)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.token_issue_failed")
			return
		}
		sessionID, err := ctx.Auth.SaveRefreshToken(r.Context(), result.UserID, result.TenantID, pair.RefreshHash, pair.RefreshFamilyID,
			req.DeviceID, req.DeviceName, clientIP(r), r.UserAgent(), pair.RefreshExpiresAt)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.session_create_failed")
			return
		}
		if err := bindAccessSession(ctx, &pair, result.UserID, result.Username, result.TokenVersion, result.TenantID, sessionID); err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.token_issue_failed")
			return
		}
		_ = ctx.Auth.RecordLoginSuccess(r.Context(), result.UserID, result.TenantID, result.Username, clientIP(r), r.UserAgent())
		touchTenantLastUsed(ctx, r.Context(), result.UserID, result.TenantID)
		writeRefreshCookie(w, ctx, pair.RefreshToken)
		w.WriteHeader(http.StatusCreated)
		resp := pairResponse(ctx, pair)
		ok(w, r, map[string]any{
			"accessToken": resp.AccessToken, "tokenType": resp.TokenType, "expiresIn": resp.ExpiresIn,
			"tenantId": result.TenantID, "tenantName": result.TenantName,
		})
	}
}

// ---------------------------------------------------------------------------
// Membership
// ---------------------------------------------------------------------------

// checkPositionsAssignable runs the disabled-position guard (the position
// counterpart of the disabled-role check) and writes the error response itself
// when it fails. It returns false when the caller must stop.
func checkPositionsAssignable(ctx *app.Context, w http.ResponseWriter, r *http.Request, positionIDs []int64) bool {
	ids := make([]uint64, 0, len(positionIDs))
	for _, id := range positionIDs {
		if id > 0 {
			ids = append(ids, uint64(id))
		}
	}
	err := ctx.Auth.AssertPositionsAssignable(r.Context(), ids)
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrPositionDisabled):
		fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.rbac.position_disabled")
		return false
	default:
		fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
		return false
	}
}

type createInviteRequest struct {
	Email         string  `json:"email"`
	RoleIDs       []int64 `json:"roleIds"`
	DepartmentID  *uint64 `json:"departmentId"`
	PositionIDs   []int64 `json:"positionIds"`
	IsTenantAdmin bool    `json:"isTenantAdmin"`
	TTLHours      int     `json:"ttlHours"`
}

type createInviteResponse struct {
	Invite store.Invite `json:"invite"`
	// Token is returned exactly once. Only its hash is stored.
	Token string `json:"token"`
}

func createInviteHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, okTenant := ctxkey.TenantIDFrom(r.Context())
		userID, okUser := currentUserID(r.Context())
		if !okTenant || tenantID == 0 || !okUser {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.tenant_invalid")
			return
		}
		var req createInviteRequest
		if !decode(w, r, &req) {
			return
		}
		req.Email = strings.TrimSpace(req.Email)
		if req.Email == "" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.email_required")
			return
		}
		if err := validation.ValidateEmail(req.Email); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.email_invalid")
			return
		}
		// Roles are required; tenant-admin invites still need an explicit set
		// (the store merges the built-in admin role when the flag is on).
		if len(req.RoleIDs) == 0 && !req.IsTenantAdmin {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		// Invites bypass UpdateMember, so the privilege ceiling must be
		// enforced here too. Resolving the caller's real scope keeps a narrow
		// administrator from minting a tenant administrator or an ALL-scope
		// role it does not hold itself.
		scope, valid := requestUserDataScope(ctx, w, r)
		if !valid {
			return
		}
		if !scope.All && req.IsTenantAdmin {
			fail(w, r, http.StatusForbidden, 40300, "errors.rbac.scope_escalation")
			return
		}
		if !scope.All && req.DepartmentID != nil && !scope.AllowsDepartment(*req.DepartmentID) {
			fail(w, r, http.StatusForbidden, 40302, "errors.user_move_scope")
			return
		}
		roleIDs := make([]uint64, 0, len(req.RoleIDs))
		for _, roleID := range req.RoleIDs {
			if roleID > 0 {
				roleIDs = append(roleIDs, uint64(roleID))
			}
		}
		if err := ctx.Auth.AssertRolesAssignable(r.Context(), scope, roleIDs); err != nil {
			if errors.Is(err, store.ErrScopeEscalation) {
				fail(w, r, http.StatusForbidden, 40300, "errors.rbac.scope_escalation")
				return
			}
			if errors.Is(err, store.ErrRoleDisabled) {
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.rbac.role_disabled")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if !checkPositionsAssignable(ctx, w, r, req.PositionIDs) {
			return
		}
		// Invites are delivered by email; without a usable default SMTP
		// account the invite would be created but never sent, so refuse
		// before writing anything.
		if !ctx.MailConfigured(r.Context()) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_not_configured")
			return
		}
		// TTL comes from the tenant-effective config (platform value unless the
		// tenant overrides security.inviteTtlHours); client values are ignored.
		req.TTLHours = configIntEffectiveWithDefault(r.Context(), ctx.Auth, "security.inviteTtlHours", 0, 72, 1, 24*30)
		ttl := time.Duration(req.TTLHours) * time.Hour
		invite, token, err := ctx.Tenants.CreateInvite(r.Context(), store.InviteInput{
			TenantID: tenantID, Email: req.Email,
			RoleIDs: req.RoleIDs, DepartmentID: req.DepartmentID, PositionIDs: req.PositionIDs,
			TenantAdmin: req.IsTenantAdmin, InvitedBy: userID, TTL: ttl,
		})
		switch {
		case errors.Is(err, store.ErrAlreadyMember):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.already_member")
			return
		case errors.Is(err, store.ErrInviteEmailRequired):
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.email_required")
			return
		case errors.Is(err, store.ErrDepartmentDisabled):
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.org.department_disabled")
			return
		case errors.Is(err, store.ErrRoleDisabled):
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.rbac.role_disabled")
			return
		case errors.Is(err, store.ErrPositionDisabled):
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.rbac.position_disabled")
			return
		case errors.Is(err, store.ErrRelationOutOfTenant):
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.user.relation_out_of_tenant")
			return
		case err != nil:
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		w.WriteHeader(http.StatusCreated)
		ok(w, r, createInviteResponse{Invite: invite, Token: token})
		deliverInvite(ctx, r, invite, token, userID, false)
	}
}

// requestScheme is http unless TLS or X-Forwarded-Proto says otherwise.
func requestScheme(r *http.Request) string {
	if r != nil && (r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
		return "https"
	}
	return "http"
}

// requestOrigin returns the browser-facing origin for links in outbound mail.
// The Origin header is the admin UI's own origin (the API may sit behind a
// different host/port in development); Host + X-Forwarded-* is the fallback
// for non-browser callers.
func requestOrigin(r *http.Request) string {
	if r == nil {
		return ""
	}
	origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	if strings.HasPrefix(origin, "http://") || strings.HasPrefix(origin, "https://") {
		return origin
	}
	host := strings.TrimSpace(r.Host)
	if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); forwarded != "" {
		host = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	if host == "" {
		return ""
	}
	return requestScheme(r) + "://" + host
}

// tenantInviteBaseURL builds the invite-link origin from the tenant's domain
// (or {slug}.{baseDomain}). When none is configured it falls back to the
// caller's browser origin so invitations still go out in local deployments.
func tenantInviteBaseURL(ctx *app.Context, r *http.Request, tenantID uint64) string {
	if ctx != nil && ctx.Tenants != nil && tenantID != 0 {
		if host, err := ctx.Tenants.InviteHost(r.Context(), tenantID); err == nil {
			host = strings.TrimSpace(host)
			if host != "" {
				return requestScheme(r) + "://" + host
			}
		}
	}
	return requestOrigin(r)
}

// deliverInvite fans out best-effort mail and in-app notification after the
// invite row exists. Failures never invalidate the invitation — the admin
// still has the one-time copy link from the create response. wait=true sends
// inline so a caller that must report the outcome gets sent/failed/skipped
// instead of the in-flight "pending" status.
func deliverInvite(ctx *app.Context, r *http.Request, invite store.Invite, token string, inviterID uint64, wait bool) string {
	reqCtx := r.Context()
	// Invite links use the tenant domain / slug host. Without one, fall back
	// to the caller's browser origin so local deployments still send mail.
	baseURL := tenantInviteBaseURL(ctx, r, invite.TenantID)
	link := "/auth/invite/" + token
	if baseURL != "" {
		link = inviteLinkURL(baseURL, token)
	}
	if invite.TenantName == "" || invite.ExpiresAt.IsZero() {
		if full, err := ctx.Tenants.InviteByToken(reqCtx, token); err == nil {
			if invite.TenantName == "" {
				invite.TenantName = full.TenantName
			}
			if invite.ExpiresAt.IsZero() {
				invite.ExpiresAt = full.ExpiresAt
			}
		}
	}
	notifyUserID := invite.InvitedUserID
	if notifyUserID == 0 && strings.TrimSpace(invite.Email) != "" && ctx.Auth != nil {
		if id, err := ctx.Auth.FindActiveUserIDByEmail(reqCtx, invite.Email); err == nil {
			notifyUserID = id
		}
	}
	if notifyUserID != 0 {
		// Store message IDs + template data so list/detail localize per
		// Accept-Language. Inbox detail renders RichTextContent; keep a
		// same-origin path when the tenant has no public domain yet.
		data := map[string]any{
			"Link":      html.EscapeString(link),
			"ExpiresAt": invite.ExpiresAt.Format("2006-01-02 15:04"),
		}
		titleKey := "invite.notify.title_generic"
		htmlKey := "invite.notify.html_generic"
		if name := strings.TrimSpace(invite.TenantName); name != "" {
			data["TenantName"] = html.EscapeString(name)
			titleKey = "invite.notify.title"
			htmlKey = "invite.notify.html"
		}
		title := pkgi18n.StoredMessage(titleKey, data)
		content := pkgi18n.StoredMessage(htmlKey, data)
		_ = ctx.Tenants.NotifyInviteUser(reqCtx, invite.TenantID, notifyUserID, invite.ID, title, content)
	}
	if strings.TrimSpace(invite.Email) == "" || baseURL == "" {
		_ = ctx.Tenants.MarkInviteDelivery(reqCtx, invite.ID, store.InviteMailSkipped, "")
		return store.InviteMailSkipped
	}
	_ = ctx.Tenants.MarkInviteDelivery(reqCtx, invite.ID, store.InviteMailPending, "")
	// The recipient has no known language, so the invitation is written in the
	// inviter's interface language, captured before the background send loses
	// the request.
	lang := pkgi18n.Lang(r)
	if wait {
		return sendInviteEmail(ctx, lang, baseURL, token, invite.ID, inviterID)
	}
	go sendInviteEmail(ctx, lang, baseURL, token, invite.ID, inviterID)
	return store.InviteMailPending
}

// sendInviteEmail renders and delivers the invitation link on a background
// context; a process restart mid-send leaves the invite "pending", which the
// UI renders as still sending. A delivery failure never invalidates the
// invitation — the admin copies the one-time link by hand instead.
func sendInviteEmail(ctx *app.Context, lang, baseURL, token string, inviteID, inviterID uint64) string {
	bgCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Reload with the tenant name; the create response row does not carry it.
	full, err := ctx.Tenants.InviteByToken(bgCtx, token)
	if err != nil {
		_ = ctx.Tenants.MarkInviteDelivery(bgCtx, inviteID, store.InviteMailFailed, "reload invite: "+err.Error())
		return store.InviteMailFailed
	}
	if strings.TrimSpace(full.Email) == "" {
		_ = ctx.Tenants.MarkInviteDelivery(bgCtx, inviteID, store.InviteMailSkipped, "")
		return store.InviteMailSkipped
	}
	inviter, inviterEmail := "", ""
	if user, err := ctx.Auth.FindUserByID(bgCtx, inviterID); err == nil {
		inviter = user.Nickname
		if strings.TrimSpace(inviter) == "" {
			inviter = user.Username
		}
		inviterEmail = strings.TrimSpace(user.Email)
	}

	if strings.TrimSpace(inviter) == "" {
		inviter = mailTextForLang(ctx.Translator, lang, "mail.invite_inviter_fallback", "管理员", nil)
	}
	link := inviteLinkURL(baseURL, token)
	expiresAt := full.ExpiresAt.Format("2006-01-02 15:04")
	def, override, enabled := loadMailTemplate(bgCtx, ctx.Auth, mailtemplate.CodeTenantInvite, lang)
	if !enabled {
		// Disabled invite template: skip delivery and record the skip so the
		// operator falls back to copying the one-time link by hand.
		reason := "mail template disabled"
		if err := ctx.Tenants.MarkInviteDelivery(bgCtx, inviteID, store.InviteMailSkipped, reason); err != nil {
			logx.Errorf("invite %d mail skipped (template disabled) but status write failed: %v", inviteID, err)
		}
		sentAt := time.Now()
		effective := mailtemplate.Merge(def, lang, override)
		_ = ctx.Tenants.LogMail(bgCtx, store.MailLogInput{
			TenantID: full.TenantID, Source: store.MailSourceInvite, Recipient: full.Email,
			Subject: effective.Subject, Content: "", Status: store.MailStatusSkipped,
			Error: reason, SentAt: &sentAt,
			TemplateCode: def.Code, TemplateLang: mailtemplate.NormalizeLang(lang),
		})
		return store.InviteMailSkipped
	}
	subject, htmlBody, body, err := mailtemplate.Render(lang, def, override, map[string]string{
		"site_name":   mailSiteName(bgCtx, ctx.Auth, lang),
		"inviter":     inviter,
		"tenant_name": full.TenantName,
		"invite_url":  link,
		"expires_at":  expiresAt,
	})
	if err != nil {
		if markErr := ctx.Tenants.MarkInviteDelivery(bgCtx, inviteID, store.InviteMailFailed, "render mail: "+err.Error()); markErr != nil {
			logx.Errorf("invite %d mail render failed and status write also failed: %v", inviteID, markErr)
		}
		return store.InviteMailFailed
	}
	return ctx.SendInviteMailWithStatus(inviteID, full.TenantID, inviterEmail, full.Email, subject, body, htmlBody, def.Code, mailtemplate.NormalizeLang(lang))
}

// mailTextForLang renders one mail message for a language captured at request
// time. The seed-language literal keeps background callers and unit tests
// working when no translator is configured.
func mailTextForLang(translator *pkgi18n.Translator, lang, key, fallback string, data map[string]any) string {
	if value := translator.TByLang(lang, key, data); value != key {
		return value
	}
	return fallback
}

// inviteLinkURL mirrors the frontend inviteLink(): {origin}/auth/invite/{token}.
func inviteLinkURL(baseURL, token string) string {
	return strings.TrimRight(baseURL, "/") + "/auth/invite/" + token
}

func listInviteCandidatesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, okTenant := ctxkey.TenantIDFrom(r.Context())
		if !okTenant || tenantID == 0 {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.tenant_invalid")
			return
		}
		items, err := ctx.Tenants.ListInviteCandidates(
			r.Context(), tenantID, r.URL.Query().Get("keyword"), queryInt(r.URL.Query().Get("limit"), 20),
		)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, items)
	}
}

func listInvitesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		// Super administrators audit invitations across every tenant; a tenant
		// caller still needs a resolved tenant and only sees its own rows (RLS).
		allTenants := platformCaller(r, ctx)
		if !allTenants && tenantID == 0 {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.tenant_invalid")
			return
		}
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		items, total, err := ctx.Tenants.ListInvites(r.Context(), tenantID, store.InviteListFilter{
			Page:       page,
			PageSize:   pageSize,
			Status:     strings.TrimSpace(query.Get("status")),
			Keyword:    strings.TrimSpace(query.Get("keyword")),
			AllTenants: allTenants,
		})
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		positionIDs := make([]uint64, 0, len(items)*2)
		for _, item := range items {
			for _, id := range item.PositionIDs {
				if id > 0 {
					positionIDs = append(positionIDs, uint64(id))
				}
			}
		}
		// The refs lookup runs on the request's tenant session, so it cannot
		// resolve other tenants' positions in the cross-tenant view. Leave
		// PositionRefs empty there and let the list fall back to PositionNames
		// (already resolved inside the platform transaction).
		if len(positionIDs) > 0 && !allTenants {
			refs, refErr := ctx.Auth.PositionRefsByIDs(r.Context(), positionIDs)
			if refErr != nil {
				fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
				return
			}
			for i := range items {
				items[i].PositionRefs = positionRefsOf(refs, items[i].PositionIDs)
			}
		}
		ok(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}

// positionRefsOf projects a row's position ids onto the resolved refs, keeping
// the order the list query returned. Unknown ids (a row purged mid-flight) are
// skipped; disabled ones are not, because the caller still references them.
func positionRefsOf(refs map[uint64]store.PositionRef, ids []int64) []store.PositionRef {
	if len(ids) == 0 {
		return nil
	}
	out := make([]store.PositionRef, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if ref, ok := refs[uint64(id)]; ok {
			out = append(out, ref)
		}
	}
	return out
}

// attachMemberPositionRefs adds the enabled flag to each member's positions in
// one batch query. It runs in the handler because the store keeps member rows
// free of display concerns; the request transaction is still open here, so the
// refs and the rows come from the same snapshot.
func attachMemberPositionRefs(ctx context.Context, auth store.AuthStore, items []store.Member) error {
	ids := make([]uint64, 0, len(items)*2)
	for _, item := range items {
		for _, id := range item.PositionIDs {
			if id > 0 {
				ids = append(ids, uint64(id))
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	refs, err := auth.PositionRefsByIDs(ctx, ids)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].PostRefs = positionRefsOf(refs, items[i].PositionIDs)
	}
	return nil
}

func deleteInviteHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, okTenant := ctxkey.TenantIDFrom(r.Context())
		id, okID := pathID(r)
		if !okTenant || tenantID == 0 || !okID {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		err := ctx.Tenants.RevokeInvite(r.Context(), tenantID, id)
		if errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.invite_invalid")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func listMembersHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, okTenant := ctxkey.TenantIDFrom(r.Context())
		if !okTenant || tenantID == 0 {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.tenant_invalid")
			return
		}
		scope, valid := requestUserDataScope(ctx, w, r)
		if !valid {
			return
		}
		items, err := ctx.Tenants.ListMembers(r.Context(), tenantID, &scope)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if err := attachMemberPositionRefs(r.Context(), ctx.Auth, items); err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, items)
	}
}

type memberUpdateRequest struct {
	Enabled       *bool   `json:"enabled"`
	IsTenantAdmin *bool   `json:"isTenantAdmin"`
	DepartmentID  *uint64 `json:"departmentId"`
	RoleIDs       []int64 `json:"roleIds"`
	PositionIDs   []int64 `json:"positionIds"`
}

func updateMemberHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, okTenant := ctxkey.TenantIDFrom(r.Context())
		userID, okID := pathID(r)
		if !okTenant || tenantID == 0 || !okID {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		var req memberUpdateRequest
		if !decode(w, r, &req) {
			return
		}
		// Match the members UI: an administrator must not disable or demote
		// themselves. Store.UpdateMember also refuses demoting/disabling the
		// tenant's last administrator (ErrLastTenantAdmin).
		if currentID, ok := currentUserID(r.Context()); ok && currentID == userID {
			if req.Enabled != nil && !*req.Enabled {
				fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.member_disable_self")
				return
			}
			if req.IsTenantAdmin != nil && !*req.IsTenantAdmin {
				fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.member_demote_self")
				return
			}
		}
		// Same boundary as the tenant member page: a caller whose data scope
		// does not cover the target must not change its status, department or
		// role set, and must not move it to a department outside that scope.
		scope, valid := requestUserDataScope(ctx, w, r)
		if !valid {
			return
		}
		if !dataScopeCoversUser(ctx, w, r, scope, userID) {
			return
		}
		if !scope.All && req.DepartmentID != nil && !scope.AllowsDepartment(*req.DepartmentID) {
			fail(w, r, http.StatusForbidden, 40302, "errors.user_move_scope")
			return
		}
		// Promoting to tenant administrator hands out the built-in ALL-scope
		// role, so it is an administrator operation. So is awarding any other
		// ALL-scope role through the role picker.
		if !scope.All && req.IsTenantAdmin != nil && *req.IsTenantAdmin {
			fail(w, r, http.StatusForbidden, 40300, "errors.rbac.scope_escalation")
			return
		}
		// A disabled role is not newly assignable by anyone, ALL-scope callers
		// included. Roles already held by the member are grandfathered, so an
		// unrelated edit does not silently drop a reference whose role was
		// disabled later.
		roleIDs := make([]uint64, 0, len(req.RoleIDs))
		for _, roleID := range req.RoleIDs {
			if roleID > 0 {
				roleIDs = append(roleIDs, uint64(roleID))
			}
		}
		currentRoleIDs, err := ctx.Auth.UserRoleIDsIncludingDisabled(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if err := ctx.Auth.AssertRolesAssignable(r.Context(), scope, roleIDs, currentRoleIDs); err != nil {
			if errors.Is(err, store.ErrScopeEscalation) {
				fail(w, r, http.StatusForbidden, 40300, "errors.rbac.scope_escalation")
				return
			}
			if errors.Is(err, store.ErrRoleDisabled) {
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.rbac.role_disabled")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		// Disabled positions are diff-checked in UpdateMember (kept positions
		// pass, added ones are refused), so no handler-level check here.
		err = ctx.Tenants.UpdateMember(r.Context(), tenantID, userID, store.MemberUpdate{
			Enabled: req.Enabled, IsTenantAdmin: req.IsTenantAdmin,
			DepartmentID: req.DepartmentID, RoleIDs: req.RoleIDs,
			PositionIDs: req.PositionIDs,
		})
		switch {
		case errors.Is(err, store.ErrLastTenantAdmin):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.member_last_admin")
			return
		case errors.Is(err, store.ErrMemberNotFound):
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.member_not_found")
			return
		case errors.Is(err, store.ErrRoleDisabled):
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.rbac.role_disabled")
			return
		case errors.Is(err, store.ErrPositionDisabled):
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.rbac.position_disabled")
			return
		case errors.Is(err, store.ErrDepartmentDisabled):
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.org.department_disabled")
			return
		case err != nil:
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		// Role membership feeds the Redis permission cache. Drop it whenever
		// the admin flag, role set, or disabled status may have changed so the
		// next request does not keep evaluating the previous role list.
		if req.IsTenantAdmin != nil || req.RoleIDs != nil || (req.Enabled != nil && !*req.Enabled) {
			ctx.InvalidateUserPermissionCache(userID)
		}
		// A disabled member loses the tenant immediately; close the live socket
		// instead of waiting for the access token to expire.
		if req.Enabled != nil && !*req.Enabled {
			_ = ctx.WS.KickUser(tenantID, userID)
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func removeMemberHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID, okTenant := ctxkey.TenantIDFrom(r.Context())
		userID, okID := pathID(r)
		if !okTenant || tenantID == 0 || !okID {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		// Match delete-user and the members UI: unbinding yourself would drop
		// the only session that can still administer this tenant.
		if currentID, ok := currentUserID(r.Context()); ok && currentID == userID {
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.member_unbind_self")
			return
		}
		if !requestCanAccessUser(ctx, w, r, userID) {
			return
		}
		err := ctx.Tenants.RemoveMember(r.Context(), tenantID, userID)
		switch {
		case errors.Is(err, store.ErrLastTenantAdmin):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.member_last_admin")
			return
		case errors.Is(err, store.ErrNotFound):
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.member_not_found")
			return
		case err != nil:
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		// The membership is gone, so a live socket must not keep receiving this
		// tenant's broadcasts until its access token expires.
		_ = ctx.WS.KickUser(tenantID, userID)
		// resolveTenant already rejects the removed account, but the cached
		// role list would still hand the old grants back if the account is
		// re-invited before the cache TTL expires.
		ctx.InvalidateUserPermissionCache(userID)
		ok(w, r, map[string]bool{"success": true})
	}
}
