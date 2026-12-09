// Package httpapi is the HTTP layer: route declarations, thin handlers, and
// the middleware chain (localize, plugin gate, authenticate, tenant, audit, guard).
package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/crypto/bcrypt"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/httpapi/logic"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/internal/validation"
)

const dummyPasswordHash = "$2a$10$4N0mDjsKXQ16kQOyJVXMV.NfP5jgv5FQLm9K3dU8Jq4jf9fctG/Ju"

type loginRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	CaptchaID   string `json:"captchaId"`
	CaptchaCode string `json:"captchaCode"`
	DeviceID    string `json:"deviceId"`
	DeviceName  string `json:"deviceName"`
}

type refreshRequest struct {
	RefreshToken string `json:"refreshToken"`
	DeviceID     string `json:"deviceId"`
	DeviceName   string `json:"deviceName"`
}

type logoutRequest struct {
	RefreshToken string `json:"refreshToken"`
}

type tokenResponse struct {
	AccessToken      string `json:"accessToken"`
	TokenType        string `json:"tokenType"`
	ExpiresIn        int64  `json:"expiresIn"`
	RefreshExpiresIn int64  `json:"refreshExpiresIn"`
}

type profileResponse struct {
	ID                 uint64          `json:"id"`
	UserID             string          `json:"userId"`
	Username           string          `json:"username"`
	Nickname           string          `json:"nickname"`
	Email              string          `json:"email"`
	Mobile             string          `json:"mobile"`
	Avatar             string          `json:"avatar"`
	DepartmentName     string          `json:"departmentName"`
	Roles              []string        `json:"roles"`
	RoleNames          []string        `json:"roleNames"`
	Permissions        []string        `json:"permissions"`
	HomePath           string          `json:"homePath"`
	IsSuperAdmin       bool            `json:"isSuperAdmin"`
	MustChangePassword bool            `json:"mustChangePassword"`
	PasswordMinLength  int             `json:"passwordMinLength"`
	TenantID           uint64          `json:"tenantId"`
	Tenants            []profileTenant `json:"tenants"`
	Gender             int8            `json:"gender"`
	Birthday           *string         `json:"birthday"`
	Bio                string          `json:"bio"`
	Enabled            bool            `json:"enabled"`
	CreatedAt          time.Time       `json:"createdAt"`
	UpdatedAt          time.Time       `json:"updatedAt"`
	LastLoginAt        *time.Time      `json:"lastLoginAt"`
	PasswordChangedAt  *time.Time      `json:"passwordChangedAt"`
	PositionNames      []string        `json:"positionNames"`
	// Positions carries the same set with the enabled flag: a disabled position
	// is still held by the member, so the profile shows it as inactive instead
	// of dropping it. PositionNames stays for callers that only need the text.
	Positions []store.PositionRef `json:"positions"`
}

// nullTimePtr renders an optional timestamp as null instead of a zero date.
func nullTimePtr(value sql.NullTime) *time.Time {
	if !value.Valid {
		return nil
	}
	stamp := value.Time
	return &stamp
}

// nullDatePtr renders an optional calendar date as YYYY-MM-DD, or null.
func nullDatePtr(value sql.NullTime) *string {
	if !value.Valid {
		return nil
	}
	day := value.Time.Format("2006-01-02")
	return &day
}

type routeNode struct {
	ID        uint64       `json:"-"`
	ParentID  uint64       `json:"-"`
	Path      string       `json:"path"`
	Name      string       `json:"name"`
	Component string       `json:"component,omitempty"`
	Redirect  string       `json:"redirect,omitempty"`
	Meta      routeMeta    `json:"meta"`
	Children  []*routeNode `json:"children,omitempty"`
}

type routeMeta struct {
	Title string `json:"title"`
	Icon  string `json:"icon,omitempty"`
	Order int    `json:"order"`
}

func loginHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req loginRequest
		if !decode(w, r, &req) {
			return
		}
		req.Username = strings.TrimSpace(req.Username)
		if req.Username == "" || req.Password == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.username_password_required")
			return
		}

		authLogic := logic.NewAuthLogic(logicContext(ctx))
		securitySettings, settingsErr := authLogic.LoginSecuritySettings(r.Context())
		if settingsErr != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}

		user, err := authLogic.FindUserByUsername(r.Context(), req.Username)
		failedCountHint := 0
		if err == nil {
			failedCountHint = user.FailedLoginCount
		} else if errors.Is(err, sql.ErrNoRows) {
			failedCountHint = unknownFailCount(ctx, r.Context(), req.Username)
		}
		needCaptcha := shouldRequireCaptcha(securitySettings.CaptchaEnabled)
		if needCaptcha {
			if verifyErr := verifyAndConsumeCaptcha(ctx, r.Context(), req.CaptchaID, req.CaptchaCode); verifyErr != nil {
				msg := "errors.captcha_required"
				reason := "required"
				if errors.Is(verifyErr, errCaptchaInvalid) {
					msg = "errors.captcha_invalid"
					reason = "invalid"
				} else if errors.Is(verifyErr, errCaptchaExpired) {
					msg = "errors.captcha_expired"
					reason = "expired"
				}
				until := time.Now().Add(loginFailureCoolDown)
				lockData := newLoginLockData(until, loginFailureCoolDown, false, failedCountHint, securitySettings.MaxAttempts, true)
				lockData.CaptchaError = reason
				failData(w, r, http.StatusBadRequest, 40002, msg, lockData)
				return
			}
		}

		if errors.Is(err, sql.ErrNoRows) {
			_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(req.Password))
			// Unknown usernames have no account row to lock, so the failure count
			// lives in Redis (keyed by username, refreshed on each attempt). Feed it
			// into the penalty so repeated wrong passwords lock just like a real account.
			nextCount := bumpUnknownFailCount(ctx, r.Context(), req.Username)
			until, duration, locked := resolveLoginFailurePenalty(nextCount, securitySettings)
			_ = ctx.Auth.RecordLoginFailure(r.Context(), 0, req.Username, clientIP(r), r.UserAgent(), "login_log.reason.invalid_credentials", nil)
			captchaRequired := shouldRequireCaptcha(securitySettings.CaptchaEnabled)
			msg, msgData := loginFailureMessageKey(nextCount, locked, securitySettings.MaxAttempts)
			data := newLoginLockData(until, duration, locked, nextCount, securitySettings.MaxAttempts, captchaRequired)
			if locked {
				failData(w, r, http.StatusLocked, 42301, msg, data, msgData)
				return
			}
			failData(w, r, http.StatusUnauthorized, 40101, msg, data, msgData)
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		if !user.Enabled {
			_ = ctx.Auth.RecordLoginFailure(r.Context(), loginAttemptTenant(r.Context(), ctx, &user), req.Username, clientIP(r), r.UserAgent(), "login_log.reason.account_disabled", nil)
			fail(w, r, http.StatusForbidden, 40301, "errors.account_disabled")
			return
		}
		if user.LockedUntil.Valid && user.LockedUntil.Time.After(time.Now()) {
			remaining := time.Until(user.LockedUntil.Time)
			if shouldEnforceLoginWait(remaining) {
				locked := isAccountLockWait(user.FailedLoginCount, securitySettings.MaxAttempts, remaining)
				msg := "errors.retry_later"
				status, code := http.StatusUnauthorized, 40101
				if locked {
					msg = "errors.locked"
					status, code = http.StatusLocked, 42301
				}
				captchaRequired := shouldRequireCaptcha(securitySettings.CaptchaEnabled)
				failData(w, r, status, code, msg, newLoginLockData(user.LockedUntil.Time, remaining, locked, user.FailedLoginCount, securitySettings.MaxAttempts, captchaRequired))
				return
			}
		}
		if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
			nextCount := user.FailedLoginCount + 1
			until, duration, locked := resolveLoginFailurePenalty(nextCount, securitySettings)
			_ = ctx.Auth.RecordLoginFailure(r.Context(), loginAttemptTenant(r.Context(), ctx, &user), req.Username, clientIP(r), r.UserAgent(), "login_log.reason.invalid_credentials", &until)
			captchaRequired := shouldRequireCaptcha(securitySettings.CaptchaEnabled)
			msg, msgData := loginFailureMessageKey(nextCount, locked, securitySettings.MaxAttempts)
			data := newLoginLockData(until, duration, locked, nextCount, securitySettings.MaxAttempts, captchaRequired)
			if locked {
				failData(w, r, http.StatusLocked, 42301, msg, data, msgData)
				return
			}
			failData(w, r, http.StatusUnauthorized, 40101, msg, data, msgData)
			return
		}

		clearUnknownFailCount(ctx, r.Context(), req.Username)
		tenantID, tenantErr := issueTenantID(r.Context(), ctx, user.ID)
		if failIssuedTenant(w, r, tenantErr) || failNoTenant(w, r, tenantID, user.IsSuperAdmin) {
			return
		}
		pair, err := ctx.Tokens.Issue(user.ID, user.Username, user.TokenVersion, tenantID, 0)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.token_issue_failed")
			return
		}
		sessionID, err := ctx.Auth.SaveRefreshToken(r.Context(), user.ID, tenantID, pair.RefreshHash, pair.RefreshFamilyID,
			req.DeviceID, req.DeviceName, clientIP(r), r.UserAgent(), pair.RefreshExpiresAt)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.session_create_failed")
			return
		}
		if err := bindAccessSession(ctx, &pair, user.ID, user.Username, user.TokenVersion, tenantID, sessionID); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.token_issue_failed")
			return
		}
		_ = ctx.Auth.RecordLoginSuccess(r.Context(), user.ID, tenantID, user.Username, clientIP(r), r.UserAgent())
		touchTenantLastUsed(ctx, r.Context(), user.ID, tenantID)
		writeRefreshCookie(w, ctx, pair.RefreshToken)
		ok(w, r, pairResponse(ctx, pair))
	}
}

func refreshHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req refreshRequest
		if r.ContentLength > 0 && !decode(w, r, &req) {
			return
		}
		if req.RefreshToken == "" {
			if cookie, cookieErr := r.Cookie(ctx.Config.RefreshCookieName); cookieErr == nil {
				req.RefreshToken = cookie.Value
			}
		}
		if req.RefreshToken == "" {
			fail(w, r, http.StatusUnauthorized, 40102, "errors.refresh_invalid")
			return
		}
		hash := security.HashOpaqueToken(req.RefreshToken)
		session, err := ctx.Auth.FindRefreshSession(r.Context(), hash)
		if err != nil {
			fail(w, r, http.StatusUnauthorized, 40102, "errors.refresh_invalid")
			return
		}
		if session.RevokedAt.Valid {
			_ = ctx.Auth.RevokeRefreshFamily(r.Context(), session.FamilyID, "refresh token reuse detected")
			fail(w, r, http.StatusUnauthorized, 40103, "errors.refresh_reuse")
			return
		}
		if !session.ExpiresAt.After(time.Now()) {
			_ = ctx.Auth.RevokeRefreshToken(r.Context(), hash, "expired")
			fail(w, r, http.StatusUnauthorized, 40104, "errors.refresh_expired")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), session.UserID)
		if err != nil || !user.Enabled {
			_ = ctx.Auth.RevokeRefreshFamily(r.Context(), session.FamilyID, "user disabled or missing")
			fail(w, r, http.StatusUnauthorized, 40105, "errors.account_unavailable")
			return
		}
		tenantID, tenantErr := refreshTenantID(r.Context(), ctx, session)
		if failIssuedTenant(w, r, tenantErr) || failNoTenant(w, r, tenantID, user.IsSuperAdmin) {
			return
		}
		pair, err := ctx.Tokens.Issue(session.UserID, session.Username, user.TokenVersion, tenantID, 0)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.token_issue_failed")
			return
		}
		pair.RefreshFamilyID = session.FamilyID
		sessionID, err := ctx.Auth.RotateRefreshToken(r.Context(), session.ID, session.UserID, tenantID, pair.RefreshHash,
			pair.RefreshFamilyID, req.DeviceID, req.DeviceName, clientIP(r), r.UserAgent(), pair.RefreshExpiresAt)
		if err != nil {
			_ = ctx.Auth.RevokeRefreshFamily(r.Context(), session.FamilyID, "rotation failed")
			fail(w, r, http.StatusUnauthorized, 40103, "errors.refresh_used")
			return
		}
		if err := bindAccessSession(ctx, &pair, session.UserID, session.Username, user.TokenVersion, tenantID, sessionID); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.token_issue_failed")
			return
		}
		writeRefreshCookie(w, ctx, pair.RefreshToken)
		ok(w, r, pairResponse(ctx, pair))
	}
}

func logoutHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req logoutRequest
		if r.ContentLength > 0 && !decode(w, r, &req) {
			return
		}
		if req.RefreshToken == "" {
			if cookie, cookieErr := r.Cookie(ctx.Config.RefreshCookieName); cookieErr == nil {
				req.RefreshToken = cookie.Value
			}
		}
		// Same as single-session force logout: drop this refresh and bump
		// token_version so the current access token stops working immediately.
		if req.RefreshToken != "" {
			if err := ctx.Auth.RevokeRefreshToken(r.Context(), security.HashOpaqueToken(req.RefreshToken), "logout"); err != nil {
				// The cookie is still cleared below so the browser stops sending it,
				// but the server-side session stays online until it expires. Make
				// that failure visible instead of reporting a false success.
				logx.WithContext(r.Context()).Errorf("revoke refresh token on logout: %v", err)
			}
		}
		clearRefreshCookie(w, ctx)
		ok(w, r, map[string]bool{"success": true})
	}
}

func profileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil || !user.Enabled {
			fail(w, r, http.StatusUnauthorized, 40105, "errors.account_unavailable")
			return
		}
		roles, err := ctx.Auth.UserRoles(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.role_load_failed")
			return
		}
		// Role names are preset data: the row keeps the source-language text,
		// and sys_translation carries the other languages under role.<code>.
		// Without this the avatar menu showed 超级管理员 in an English UI.
		roles = localizePreset(r, ctx.Auth, roles,
			func(role store.UserRole) []string {
				return []string{"role." + role.Code}
			},
			func(role *store.UserRole, values map[string]string) {
				if s, ok := values["role."+role.Code]; ok {
					role.Name = s
				}
			})
		roleCodes := make([]string, 0, len(roles))
		roleNames := make([]string, 0, len(roles))
		for _, role := range roles {
			roleCodes = append(roleCodes, role.Code)
			roleNames = append(roleNames, role.Name)
		}
		permissions, err := ctx.Auth.PermissionCodes(r.Context(), userID, user.IsSuperAdmin)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.permission_load_failed")
			return
		}
		department, err := ctx.Auth.UserDepartmentRef(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.department_load_failed")
			return
		}
		// The department name is preset data like the role names above: the
		// stored text is the source, sys_translation carries the rest.
		department = localizeRef(r, ctx.Auth, "dept.", department)
		positions, err := ctx.Auth.UserPositions(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.position_load_failed")
			return
		}
		positions = localizePreset(r, ctx.Auth, positions,
			func(position store.PositionRef) []string { return []string{"post." + position.Code} },
			func(position *store.PositionRef, values map[string]string) {
				if s, ok := values["post."+position.Code]; ok {
					position.Name = s
				}
			})
		positionNames := make([]string, 0, len(positions))
		for _, position := range positions {
			positionNames = append(positionNames, position.Name)
		}
		settings, err := ctx.Auth.LoginSecuritySettings(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.password_policy_load_failed")
			return
		}
		avatar := ""
		if user.AvatarFileID.Valid {
			avatar = systemPublicFileURL(uint64(user.AvatarFileID.Int64))
		}
		tenantID, tenants, tenantErr := profileTenants(r, ctx, userID)
		if tenantErr != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.tenant_load_failed")
			return
		}
		ok(w, r, profileResponse{
			ID: user.ID, UserID: strconv.FormatUint(user.ID, 10),
			Username: user.Username, Nickname: user.Nickname, Email: user.Email,
			Mobile: user.Mobile, Avatar: avatar, DepartmentName: department.Name,
			Roles: roleCodes, RoleNames: roleNames, Permissions: permissions, HomePath: "/analytics",
			IsSuperAdmin: user.IsSuperAdmin, MustChangePassword: user.MustChangePassword, PasswordMinLength: settings.PasswordMinLength,
			TenantID: tenantID, Tenants: tenants,
			Gender: user.Gender, Birthday: nullDatePtr(user.Birthday), Bio: user.Bio,
			Enabled: user.Enabled, CreatedAt: user.CreatedAt, UpdatedAt: user.UpdatedAt,
			LastLoginAt: nullTimePtr(user.LastLoginAt), PasswordChangedAt: nullTimePtr(user.PasswordChangedAt),
			PositionNames: positionNames,
			Positions:     positions,
		})
	}
}

type updateProfileRequest struct {
	Nickname string `json:"nickname"`
	// Gender/Birthday/Bio/Avatar are optional: a nil value keeps the stored one,
	// so an avatar-only save cannot wipe the rest of the profile.
	Gender       *int16  `json:"gender"`
	Birthday     *string `json:"birthday"`
	Bio          *string `json:"bio"`
	AvatarFileID *uint64 `json:"avatarFileId"`
}

type changePasswordRequest struct {
	OldPassword string `json:"oldPassword"`
	NewPassword string `json:"newPassword"`
}

type verifyPasswordRequest struct {
	Password string `json:"password"`
}

func updateProfileHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		var req updateProfileRequest
		if !decode(w, r, &req) {
			return
		}
		req.Nickname = strings.TrimSpace(req.Nickname)
		if req.Nickname == "" || len(req.Nickname) > 128 {
			fail(w, r, http.StatusBadRequest, 40001, "errors.profile_nickname_invalid")
			return
		}
		current, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.user_not_found")
			return
		}
		input := store.SelfProfileInput{Nickname: req.Nickname, AvatarFileID: current.AvatarFileID}
		if req.Gender != nil {
			if *req.Gender < 0 || *req.Gender > 2 {
				fail(w, r, http.StatusBadRequest, 40001, "errors.profile_gender_invalid")
				return
			}
			input.Gender = sql.NullInt16{Int16: *req.Gender, Valid: true}
		}
		if req.Birthday != nil {
			day := strings.TrimSpace(*req.Birthday)
			if day == "" {
				input.ClearBirthday = true
			} else {
				parsed, parseErr := time.ParseInLocation("2006-01-02", day, time.Local)
				if parseErr != nil {
					fail(w, r, http.StatusBadRequest, 40001, "errors.profile_birthday_invalid")
					return
				}
				input.Birthday = sql.NullTime{Time: parsed, Valid: true}
			}
		}
		if req.Bio != nil {
			bio := strings.TrimSpace(*req.Bio)
			if len([]rune(bio)) > 500 {
				fail(w, r, http.StatusBadRequest, 40001, "errors.profile_bio_invalid")
				return
			}
			input.Bio = sql.NullString{String: bio, Valid: true}
		}
		if req.AvatarFileID != nil {
			file, fileErr := ctx.Auth.FileByID(r.Context(), *req.AvatarFileID)
			if fileErr != nil || file.Status != store.FileStatusReady || file.AccessType != "public" || !strings.HasPrefix(file.MimeType, "image/") {
				fail(w, r, http.StatusBadRequest, 40002, "errors.file_not_found")
				return
			}
			input.AvatarFileID = sql.NullInt64{Int64: int64(*req.AvatarFileID), Valid: true}
		}
		before := profileAuditSnapshot(current)
		after := profileAuditSnapshot(current)
		after["nickname"] = req.Nickname
		if req.Gender != nil {
			after["gender"] = *req.Gender
		}
		if req.Birthday != nil {
			after["birthday"] = strings.TrimSpace(*req.Birthday)
		}
		if req.Bio != nil {
			after["bio"] = strings.TrimSpace(*req.Bio)
		}
		if req.AvatarFileID != nil {
			after["avatarFileId"] = *req.AvatarFileID
		}
		annotateAuditChange(r, "update", "user", strconv.FormatUint(userID, 10), current.Username, before, after)
		if err := ctx.Auth.UpdateSelfProfile(r.Context(), userID, input); err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.user_not_found")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func profileAuditSnapshot(user store.User) map[string]any {
	snapshot := map[string]any{
		"nickname": user.Nickname,
		"gender":   user.Gender,
		"bio":      user.Bio,
	}
	if user.Birthday.Valid {
		snapshot["birthday"] = user.Birthday.Time.Format("2006-01-02")
	} else {
		snapshot["birthday"] = ""
	}
	if user.AvatarFileID.Valid {
		snapshot["avatarFileId"] = uint64(user.AvatarFileID.Int64)
	} else {
		snapshot["avatarFileId"] = nil
	}
	return snapshot
}

func changePasswordHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		annotateAudit(r, "change_password", "password", strconv.FormatUint(userID, 10))
		var req changePasswordRequest
		if !decode(w, r, &req) {
			return
		}
		settings, err := ctx.Auth.LoginSecuritySettings(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.password_policy_load_failed")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil || !user.Enabled {
			fail(w, r, http.StatusUnauthorized, 40105, "errors.account_unavailable")
			return
		}
		if validation.ValidatePassword(req.NewPassword, user.Username, settings.PasswordMinLength) != nil {
			fail(w, r, http.StatusBadRequest, 40002, "errors.password_invalid")
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.OldPassword)) != nil {
			fail(w, r, http.StatusBadRequest, 40003, "errors.password_incorrect")
			return
		}
		if req.OldPassword == req.NewPassword {
			fail(w, r, http.StatusBadRequest, 40004, "errors.password_same")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.password_process_failed")
			return
		}
		if err := ctx.Auth.ChangeSelfPassword(r.Context(), userID, user.PasswordHash, string(hash)); err != nil {
			if errors.Is(err, store.ErrPasswordConflict) {
				fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.password_changed_concurrently")
				return
			}
			fail(w, r, http.StatusNotFound, 40401, "errors.user_not_found")
			return
		}
		clearRefreshCookie(w, ctx)
		ok(w, r, map[string]bool{"success": true, "reloginRequired": true})
	}
}

func verifyPasswordHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		var req verifyPasswordRequest
		if !decode(w, r, &req) {
			return
		}
		settings, err := ctx.Auth.LoginSecuritySettings(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.password_policy_load_failed")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil || !user.Enabled {
			fail(w, r, http.StatusUnauthorized, 40105, "errors.account_unavailable")
			return
		}
		if user.LockedUntil.Valid && user.LockedUntil.Time.After(time.Now()) {
			remaining := time.Until(user.LockedUntil.Time)
			if shouldEnforceLoginWait(remaining) {
				locked := isAccountLockWait(user.FailedLoginCount, settings.MaxAttempts, remaining)
				if locked {
					_ = ctx.Auth.ForceLogoutUser(r.Context(), userID)
					_ = ctx.WS.KickUserEverywhere(userID)
					failData(w, r, http.StatusLocked, 42301, "errors.unlock_forced_logout", newLoginLockData(user.LockedUntil.Time, remaining, true, user.FailedLoginCount, settings.MaxAttempts, false))
					return
				}
				until, duration, _ := resolveLoginFailurePenalty(0, settings)
				failData(w, r, http.StatusBadRequest, 40003, "errors.retry_later", newLoginLockData(until, duration, false, user.FailedLoginCount, settings.MaxAttempts, false))
				return
			}
		}
		if strings.TrimSpace(req.Password) == "" || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
			nextCount := user.FailedLoginCount + 1
			until, duration, locked := resolveLoginFailurePenalty(nextCount, settings)
			_ = ctx.Auth.RecordLoginFailure(r.Context(), loginAttemptTenant(r.Context(), ctx, &user), user.Username, clientIP(r), r.UserAgent(), "login_log.reason.invalid_credentials", &until)
			msg, msgData := unlockFailureMessageKey(nextCount, locked, settings.MaxAttempts)
			data := newLoginLockData(until, duration, locked, nextCount, settings.MaxAttempts, false)
			if locked {
				_ = ctx.Auth.ForceLogoutUser(r.Context(), userID)
				_ = ctx.WS.KickUserEverywhere(userID)
				failData(w, r, http.StatusLocked, 42301, msg, data, msgData)
				return
			}
			failData(w, r, http.StatusBadRequest, 40003, msg, data, msgData)
			return
		}
		_ = ctx.Auth.ClearLoginFailures(r.Context(), userID)
		ok(w, r, map[string]bool{"success": true})
	}
}

func permissionCodesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusUnauthorized, 40105, "errors.account_unavailable")
			return
		}
		codes, err := ctx.Auth.PermissionCodes(r.Context(), userID, user.IsSuperAdmin)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.permission_load_failed")
			return
		}
		ok(w, r, codes)
	}
}

func menusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusUnauthorized, 40105, "errors.account_unavailable")
			return
		}
		menus, err := ctx.Auth.Menus(r.Context(), userID, user.IsSuperAdmin)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.menu_load_failed")
			return
		}
		menus = localizePreset(r, ctx.Auth, menus,
			func(m store.Menu) []string { return []string{"menu." + m.Code} },
			func(m *store.Menu, v map[string]string) {
				if s, ok := v["menu."+m.Code]; ok {
					m.Name = s
				}
			})
		ok(w, r, buildRouteTree(menus))
	}
}

func pairResponse(ctx *app.Context, pair security.Pair) tokenResponse {
	return tokenResponse{
		AccessToken: pair.AccessToken, TokenType: "Bearer",
		ExpiresIn: ctx.Config.AccessExpire, RefreshExpiresIn: ctx.Config.RefreshExpire,
	}
}

// bindAccessSession re-mints the access JWT with sid set to the refresh-token
// row id so /api/system/sessions can mark the current session without the
// refresh cookie.
func bindAccessSession(ctx *app.Context, pair *security.Pair, userID uint64, username string, tokenVersion int64, tenantID, sessionID uint64) error {
	access, exp, err := ctx.Tokens.IssueAccess(userID, username, tokenVersion, tenantID, 0, sessionID)
	if err != nil {
		return err
	}
	pair.AccessToken = access
	pair.AccessExpiresAt = exp
	return nil
}

// refreshCookiePath is "/api" (not only "/api/auth") so session-admin handlers
// can resolve the caller's live refresh row via the cookie. The token itself
// stays HttpOnly; logout clears both this path and the legacy "/api/auth" path.
const refreshCookiePath = "/api"
const legacyRefreshCookiePath = "/api/auth"

func writeRefreshCookie(w http.ResponseWriter, ctx *app.Context, token string) {
	// Write both paths during the /api/auth → /api migration so a refresh
	// immediately makes the cookie visible to /api/system/sessions.
	for _, path := range []string{refreshCookiePath, legacyRefreshCookiePath} {
		http.SetCookie(w, &http.Cookie{
			Name: ctx.Config.RefreshCookieName, Value: token, Path: path,
			Domain: ctx.Config.CookieDomain, MaxAge: int(ctx.Config.RefreshExpire),
			HttpOnly: true, Secure: ctx.Config.CookieSecure, SameSite: http.SameSiteLaxMode,
		})
	}
}

func clearRefreshCookie(w http.ResponseWriter, ctx *app.Context) {
	for _, path := range []string{refreshCookiePath, legacyRefreshCookiePath} {
		http.SetCookie(w, &http.Cookie{
			Name: ctx.Config.RefreshCookieName, Value: "", Path: path,
			Domain: ctx.Config.CookieDomain, MaxAge: -1, Expires: time.Unix(1, 0),
			HttpOnly: true, Secure: ctx.Config.CookieSecure, SameSite: http.SameSiteLaxMode,
		})
	}
}

func buildRouteTree(menus []store.Menu) []*routeNode {
	nodes := make(map[uint64]*routeNode, len(menus))
	ordered := make([]*routeNode, 0, len(menus))
	for _, menu := range menus {
		meta := routeMeta{
			Title: menu.Name, Icon: menu.Icon, Order: menu.Sort,
		}
		node := &routeNode{
			ID: menu.ID, ParentID: menu.ParentID, Path: menu.RoutePath, Name: menu.Code,
			Component: menu.Component, Redirect: menu.Redirect, Meta: meta,
		}
		nodes[node.ID] = node
		ordered = append(ordered, node)
	}
	root := make([]*routeNode, 0)
	for _, node := range ordered {
		parent, exists := nodes[node.ParentID]
		if node.ParentID == 0 || !exists {
			root = append(root, node)
			continue
		}
		parent.Children = append(parent.Children, node)
	}
	for _, node := range ordered {
		if node.Redirect == "" && len(node.Children) > 0 {
			node.Redirect = node.Children[0].Path
		}
		// Directory routes are mounted under Root BasicLayout; keep layout marker only for leaf-less nodes.
		if len(node.Children) > 0 && node.Component == "BasicLayout" {
			node.Component = ""
		}
	}
	return root
}

func currentUserID(ctx context.Context) (uint64, bool) {
	value := ctx.Value(ctxkey.UserID)
	switch typed := value.(type) {
	case float64:
		return uint64(typed), typed > 0
	case int64:
		return uint64(typed), typed > 0
	case uint64:
		return typed, typed > 0
	case string:
		parsed, err := strconv.ParseUint(typed, 10, 64)
		return parsed, err == nil && parsed > 0
	default:
		return 0, false
	}
}

// clientIP resolves the caller address for audit rows, login logs, the PV
// beacon and anonymous rate limiting. Forwarding headers are client-controlled
// whenever the TCP peer is not a trusted local proxy, so they are only honored
// when RemoteAddr is loopback/private (a reverse proxy is actually in front):
// a direct public connection can put anything in X-Forwarded-For, and honoring
// it would both poison forensic logs and let attackers rotate the rate-limit
// key. Behind a trusted proxy the RIGHTMOST XFF entry wins — it is the address
// our own proxy appended and cannot be spoofed by client-added entries.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if peer := net.ParseIP(host); peer == nil || isPublicIP(peer) {
		return host
	}
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		parts := strings.Split(forwarded, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			if ip := net.ParseIP(strings.TrimSpace(parts[i])); ip != nil {
				return ip.String()
			}
		}
	}
	if realIP := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); realIP != nil {
		return realIP.String()
	}
	return host
}
