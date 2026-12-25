package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/sqlc-dev/pqtype"

	"dragz-admin/backend/internal/pkg/ctxkey"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// PublicAuthProvider is the unauthenticated projection of a provider: the login page only needs the id, type, name and sort order, never the secret.
type PublicAuthProvider struct {
	ID           uint64 `json:"id"`
	ProviderType string `json:"providerType"`
	Name         string `json:"name"`
	Sort         int    `json:"sort"`
}

// ExternalProfile is the normalised user info returned by an external provider.
type ExternalProfile struct {
	ExternalUserID string
	Username       string
	Nickname       string
	Email          string
	Mobile         string
	EmailVerified  bool
	MobileVerified bool
	Avatar         string
	RawJSON        string
}

// PublicAuthProviders returns the enabled providers for the login page.
func (r *AuthRepository) PublicAuthProviders(ctx context.Context) ([]PublicAuthProvider, error) {
	rows, err := r.queries.ListPublicAuthProviders(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]PublicAuthProvider, 0, len(rows))
	for _, row := range rows {
		items = append(items, PublicAuthProvider{
			ID: uint64(row.ID), ProviderType: row.ProviderType, Name: row.Name, Sort: int(row.Sort),
		})
	}
	return items, nil
}

// SocialProvider is one configured social sign-in entry for the personal
// center. Disabled configs are included with Enabled=false so the page can
// keep them visible and turn binding off instead of hiding them.
type SocialProvider struct {
	ID           uint64 `json:"id"`
	ProviderType string `json:"providerType"`
	Name         string `json:"name"`
	Remark       string `json:"remark"`
	Sort         int    `json:"sort"`
	Enabled      bool   `json:"enabled"`
}

// ListSocialProviders returns every non-deleted social config, enabled or not.
func (r *AuthRepository) ListSocialProviders(ctx context.Context) ([]SocialProvider, error) {
	rows, err := r.queries.ListSocialProviders(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]SocialProvider, 0, len(rows))
	for _, row := range rows {
		items = append(items, SocialProvider{
			ID: uint64(row.ID), ProviderType: row.ProviderType, Name: row.Name, Remark: row.Remark,
			Sort: int(row.Sort), Enabled: row.Enabled,
		})
	}
	return items, nil
}

// ActiveAuthProvider loads an enabled provider including its secret, which the token exchange needs.
func (r *AuthRepository) ActiveAuthProvider(ctx context.Context, providerID uint64) (AuthProvider, error) {
	row, err := r.queries.GetActiveAuthProvider(ctx, int64(providerID))
	if err != nil {
		return AuthProvider{}, err
	}
	return mapAuthProviderRow(row.ID, "admin", row.ProviderType, row.Name, "", row.ClientID, row.ClientSecretEncrypted,
		row.AuthorizationUrl, row.TokenUrl, row.UserInfoUrl, row.AgentID, row.CallbackUrl, row.Scopes,
		row.Enabled, row.Sort, row.UpdatedAt), nil
}

func profileJSON(raw string) pqtype.NullRawMessage {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return pqtype.NullRawMessage{}
	}
	if !json.Valid([]byte(raw)) {
		b, _ := json.Marshal(raw)
		return pqtype.NullRawMessage{RawMessage: b, Valid: true}
	}
	return pqtype.NullRawMessage{RawMessage: json.RawMessage(raw), Valid: true}
}

// ResolveExternalUser maps an external identity to a local user and refreshes
// the identity row in one transaction. Binding is manual only: an unbound
// external identity yields ErrOAuthBindingRequired so the caller can hand out
// a one-time bind token and let the user attach it from an existing account.
func (r *AuthRepository) ResolveExternalUser(ctx context.Context, provider AuthProvider, profile ExternalProfile) (User, error) {
	if strings.TrimSpace(profile.ExternalUserID) == "" {
		return User{}, ErrOAuthSubjectMissing
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	userID, err := q.GetUserIdentityUserID(ctx, sqlcstore.GetUserIdentityUserIDParams{
		ProviderID: provider.ID, ExternalUserID: profile.ExternalUserID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrOAuthBindingRequired
	}
	if err != nil {
		return User{}, err
	}
	if err := q.UpdateUserIdentity(ctx, sqlcstore.UpdateUserIdentityParams{
		ExternalUsername: profile.Username, ExternalEmail: profile.Email,
		ProfileJson: profileJSON(profile.RawJSON), ProviderID: provider.ID, ExternalUserID: profile.ExternalUserID,
	}); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return r.FindUserByID(ctx, userID)
}

// UserIdentitySummary is one binding row shown in the personal center's
// "社交绑定" block. The provider display fields come from the join.
type UserIdentitySummary struct {
	ID               uint64     `json:"id"`
	ProviderID       uint64     `json:"providerId"`
	ProviderType     string     `json:"providerType"`
	ProviderName     string     `json:"providerName"`
	ExternalUsername string     `json:"externalUsername"`
	ExternalEmail    string     `json:"externalEmail"`
	BoundAt          time.Time  `json:"boundAt"`
	LastLoginAt      *time.Time `json:"lastLoginAt"`
}

var (
	// ErrOAuthIdentityTaken means the external identity is already bound to
	// another local account (uk_social_user_external).
	ErrOAuthIdentityTaken = errors.New("external identity already bound")
	// ErrOAuthProviderBound means this account already holds a binding for
	// the provider (uk_social_user_user).
	ErrOAuthProviderBound = errors.New("user already bound to this provider")
	// ErrOAuthLastMethod means unbinding would leave the account without any
	// sign-in method: OAuth-created accounts carry an unlearnable random
	// password, so their last binding is the only way back in.
	ErrOAuthLastMethod = errors.New("last binding cannot be removed")
)

// ListUserIdentities returns the bindings of one account for the personal center.
func (r *AuthRepository) ListUserIdentities(ctx context.Context, userID uint64) ([]UserIdentitySummary, error) {
	rows, err := r.queries.ListUserIdentitiesByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	items := make([]UserIdentitySummary, 0, len(rows))
	for _, row := range rows {
		item := UserIdentitySummary{
			ID: uint64(row.ID), ProviderID: row.ProviderID, ProviderType: row.ProviderType,
			ProviderName:     row.ProviderName,
			ExternalUsername: row.ExternalUsername, ExternalEmail: row.ExternalEmail,
			BoundAt: row.BoundAt,
		}
		if row.LastLoginAt.Valid {
			stamp := row.LastLoginAt.Time
			item.LastLoginAt = &stamp
		}
		items = append(items, item)
	}
	return items, nil
}

// CountUserIdentities reports how many bindings the account holds. The unbind
// handler refuses to remove the last one.
func (r *AuthRepository) CountUserIdentities(ctx context.Context, userID uint64) (int64, error) {
	return r.queries.CountUserIdentitiesByUser(ctx, userID)
}

// UnbindUserIdentity removes one binding owned by the account. A missing or
// foreign row surfaces as ErrNotFound, never as silent success.
func (r *AuthRepository) UnbindUserIdentity(ctx context.Context, userID, identityID uint64) error {
	affected, err := r.queries.DeleteUserIdentity(ctx, sqlcstore.DeleteUserIdentityParams{
		ID: int64(identityID), UserID: userID,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// BindExternalIdentity attaches an external profile to an existing local
// account during manual binding. The unique constraints decide the outcome:
// the same external identity held elsewhere is ErrOAuthIdentityTaken, and a
// second binding of the same provider on this account is ErrOAuthProviderBound.
func (r *AuthRepository) BindExternalIdentity(ctx context.Context, provider AuthProvider, profile ExternalProfile, userID uint64) error {
	err := r.queries.InsertUserIdentityBind(ctx, sqlcstore.InsertUserIdentityBindParams{
		UserID: userID, ProviderID: provider.ID, ExternalUserID: profile.ExternalUserID,
		ExternalUsername: profile.Username, ExternalEmail: profile.Email,
		ProfileJson: profileJSON(profile.RawJSON),
	})
	if err != nil {
		switch ConstraintName(err) {
		case "uk_social_user_external":
			return ErrOAuthIdentityTaken
		case "uk_social_user_user":
			return ErrOAuthProviderBound
		}
		return err
	}
	return nil
}

// RecordOAuthLoginFailure appends a failed external login attempt to
// sys_login_log. Unresolved OAuth sign-ins have no tenant yet, so tenantID 0
// keeps the row in the anonymous bucket of the shared login log; callers treat
// the result as best-effort so auditing never breaks the auth flow.
func (r *AuthRepository) RecordOAuthLoginFailure(ctx context.Context, tenantID uint64, username, method, reason, ip, userAgent string) error {
	if tenantID != 0 {
		ctx = ctxkey.WithTenantID(ctx, tenantID)
	}
	return r.queries.InsertLoginLogOAuthFailure(ctx, sqlcstore.InsertLoginLogOAuthFailureParams{
		TenantID: tenantID, Username: username, LoginMethod: method,
		FailureReason: reason, Ip: ip, UserAgent: userAgent,
	})
}

// RecordOAuthLogin clears the failure counter and appends the login log entry for an external login.
// The transaction is scoped to tenantID so the login log row passes the tenant policy.
func (r *AuthRepository) RecordOAuthLogin(ctx context.Context, userID, tenantID uint64, username, method, ip, userAgent string) error {
	if tenantID != 0 {
		ctx = ctxkey.WithTenantID(ctx, tenantID)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := r.qtx(tx)
	if err := q.ClearLoginState(ctx, sqlcstore.ClearLoginStateParams{LastLoginIp: ip, ID: int64(userID)}); err != nil {
		return err
	}
	if err := q.InsertLoginLogOAuth(ctx, sqlcstore.InsertLoginLogOAuthParams{
		TenantID: tenantID,
		UserID:   sql.NullInt64{Int64: int64(userID), Valid: true},
		Username: username, LoginMethod: method, Ip: ip, UserAgent: userAgent,
	}); err != nil {
		return err
	}
	return tx.Commit()
}
