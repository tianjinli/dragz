package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/httpapi/logic"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

// Social account binding.
//
// The callback cannot ask for credentials (it is a provider redirect), so an
// unbound external identity leaves with a one-time bind token instead of a
// 403. The bind page exchanges that token plus existing account credentials
// for a full session, which makes "sign in with GitHub" work for accounts
// that pre-date the provider. The token payload lives in Redis under a UUID
// key and is consumed with GETDEL on first use, so a wrong password burns the
// token and the caller must redo the external authorization.

const (
	oauthBindKeyPrefix = "oauth:bind:"
	// oauthBindTTL is short on purpose: the user is expected to land on the
	// bind form directly from the provider redirect, not to park the link.
	oauthBindTTL = 300
)

type oauthBindState struct {
	ProviderID uint64                `json:"providerId"`
	Profile    store.ExternalProfile `json:"profile"`
	ReturnPath string                `json:"returnPath"`
}

type oauthBindRequest struct {
	BindToken  string `json:"bindToken"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	DeviceName string `json:"deviceName"`
}

func oauthBindKey(token string) string {
	return oauthBindKeyPrefix + token
}

func bindOAuthHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req oauthBindRequest
		if !decode(w, r, &req) {
			return
		}
		req.BindToken = strings.TrimSpace(req.BindToken)
		req.Username = strings.TrimSpace(req.Username)
		if req.BindToken == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_bind_token_invalid")
			return
		}
		if req.Username == "" || req.Password == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.username_password_required")
			return
		}
		// GETDEL consumes the token regardless of what happens below: the
		// external authorization cannot be replayed after a failed attempt.
		raw, err := ctx.Cache.GetDelCtx(r.Context(), oauthBindKey(req.BindToken))
		if err != nil || raw == "" {
			fail(w, r, http.StatusUnauthorized, 40113, "errors.oauth_bind_token_invalid")
			return
		}
		var state oauthBindState
		if json.Unmarshal([]byte(raw), &state) != nil || state.ProviderID == 0 {
			fail(w, r, http.StatusUnauthorized, 40113, "errors.oauth_bind_token_invalid")
			return
		}
		provider, err := ctx.Auth.ActiveAuthProvider(r.Context(), state.ProviderID)
		if err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.oauth_provider_unavailable")
			return
		}

		user, userErr := ctx.Auth.FindUserByUsername(r.Context(), req.Username)
		if errors.Is(userErr, sql.ErrNoRows) {
			// Same dummy-hash rhythm as the login handler so response timing
			// does not leak which usernames exist.
			_ = bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(req.Password))
			_ = ctx.Auth.RecordLoginFailure(r.Context(), 0, req.Username, clientIP(r), r.UserAgent(), "login_log.reason.invalid_credentials", nil)
			fail(w, r, http.StatusUnauthorized, 40101, "errors.invalid_credentials")
			return
		}
		if userErr != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		if !user.Enabled {
			_ = ctx.Auth.RecordLoginFailure(r.Context(), loginAttemptTenant(r.Context(), ctx, &user), req.Username, clientIP(r), r.UserAgent(), "login_log.reason.account_disabled", nil)
			fail(w, r, http.StatusForbidden, 40301, "errors.account_disabled")
			return
		}
		if user.LockedUntil.Valid && user.LockedUntil.Time.After(time.Now()) {
			fail(w, r, http.StatusLocked, 42301, "errors.locked")
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
			var lockUntil *time.Time
			if settings, settingsErr := logic.NewAuthLogic(logicContext(ctx)).LoginSecuritySettings(r.Context()); settingsErr == nil {
				until, _, _ := resolveLoginFailurePenalty(user.FailedLoginCount+1, settings)
				lockUntil = &until
			}
			_ = ctx.Auth.RecordLoginFailure(r.Context(), loginAttemptTenant(r.Context(), ctx, &user), req.Username, clientIP(r), r.UserAgent(), "login_log.reason.invalid_credentials", lockUntil)
			fail(w, r, http.StatusUnauthorized, 40101, "errors.invalid_credentials")
			return
		}

		if err := ctx.Auth.BindExternalIdentity(r.Context(), provider, state.Profile, user.ID); err != nil {
			reason := "oauth_audit.reason.bind_failed"
			switch {
			case errors.Is(err, store.ErrOAuthIdentityTaken):
				reason = "oauth_audit.reason.identity_taken"
				fail(w, r, http.StatusConflict, 40901, "errors.oauth_identity_taken")
			case errors.Is(err, store.ErrOAuthProviderBound):
				reason = "oauth_audit.reason.provider_bound"
				fail(w, r, http.StatusConflict, 40902, "errors.oauth_provider_bound")
			default:
				fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_identity_init_failed")
			}
			pid, ptype, pname := socialBindLogProvider(provider)
			recordSocialBindLog(ctx, r, store.SocialBindLogInput{
				Event: store.SocialBindLogBind, ProviderID: pid, ProviderType: ptype,
				ProviderName: pname, UserID: user.ID, Username: user.Username,
				ExternalUserID: state.Profile.ExternalUserID, Success: false,
				FailureReason: reason, DeviceName: req.DeviceName,
			})
			return
		}

		// Binding succeeded: issue a full session exactly like the callback
		// does, so the user lands signed-in instead of re-typing credentials
		// on the login page.
		tenantID, tenantErr := issueTenantID(r.Context(), ctx, user.ID)
		if failIssuedTenant(w, r, tenantErr) || failNoTenant(w, r, tenantID, user.IsSuperAdmin) {
			return
		}
		pair, err := ctx.Tokens.Issue(user.ID, user.Username, user.TokenVersion, tenantID, 0)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.token_issue_failed")
			return
		}
		loginMethod := "oauth:" + provider.ProviderType
		sessionID, err := ctx.Auth.SaveExternalRefreshToken(r.Context(), user.ID, tenantID, pair.RefreshHash,
			pair.RefreshFamilyID, loginMethod, clientIP(r), r.UserAgent(), pair.RefreshExpiresAt)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.session_create_failed")
			return
		}
		if err := bindAccessSession(ctx, &pair, user.ID, user.Username, user.TokenVersion, tenantID, sessionID); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.token_issue_failed")
			return
		}
		_ = ctx.Auth.RecordOAuthLogin(r.Context(), user.ID, tenantID, user.Username, loginMethod, clientIP(r), r.UserAgent())
		pid, ptype, pname := socialBindLogProvider(provider)
		recordSocialBindLog(ctx, r, store.SocialBindLogInput{
			TenantID: tenantID, Event: store.SocialBindLogBind, ProviderID: pid,
			ProviderType: ptype, ProviderName: pname, UserID: user.ID,
			Username: user.Username, ExternalUserID: state.Profile.ExternalUserID, Success: true,
			DeviceName: req.DeviceName,
		})
		touchTenantLastUsed(ctx, r.Context(), user.ID, tenantID)
		writeRefreshCookie(w, ctx, pair.RefreshToken)
		ok(w, r, pairResponse(ctx, pair))
	}
}

// listSocialProvidersHandler lists every configured social sign-in entry for
// the personal center, disabled ones included, so the page can hide itself
// when nothing is configured and disable binding on disabled configs.
func listSocialProvidersHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListSocialProviders(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_methods_load_failed")
			return
		}
		ok(w, r, items)
	}
}

func listMyIdentitiesHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		items, err := ctx.Auth.ListUserIdentities(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_methods_load_failed")
			return
		}
		ok(w, r, items)
	}
}

func unbindIdentityHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		identityID, okID := pathID(r)
		if !okID {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_id_invalid")
			return
		}
		// Removing the last binding is allowed only when the account still has
		// a usable password (set by the user or an admin reset). OAuth
		// auto-registered accounts carry an unlearnable random hash, so their
		// last binding is the only way back in and must stay.
		count, err := ctx.Auth.CountUserIdentities(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		if count <= 1 {
			user, userErr := ctx.Auth.FindUserByID(r.Context(), userID)
			if userErr != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
				return
			}
			if !user.PasswordUsable {
				fail(w, r, http.StatusConflict, 40903, "errors.oauth_identity_last_method")
				return
			}
		}
		// Snapshot the identity before removal so the audit row still names
		// the provider and external account after the binding is gone.
		var auditProviderID, auditTenantID uint64
		var auditType, auditName, auditExternal string
		if identities, listErr := ctx.Auth.ListUserIdentities(r.Context(), userID); listErr == nil {
			for _, identity := range identities {
				if identity.ID == identityID {
					auditProviderID, auditType = identity.ProviderID, identity.ProviderType
					auditName, auditExternal = identity.ProviderName, identity.ExternalUsername
					break
				}
			}
		}
		auditTenantID, _ = ctxkey.TenantIDFrom(r.Context())
		if err := ctx.Auth.UnbindUserIdentity(r.Context(), userID, identityID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, 40402, "errors.oauth_identity_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		annotateAudit(r, "unbind_oauth", "auth_provider", strconv.FormatUint(identityID, 10))
		recordSocialBindLog(ctx, r, store.SocialBindLogInput{
			TenantID: auditTenantID, Event: store.SocialBindLogUnbind,
			ProviderID: auditProviderID, ProviderType: auditType, ProviderName: auditName,
			UserID: userID, ExternalUserID: auditExternal, Success: true,
		})
		ok(w, r, map[string]bool{"success": true})
	}
}
