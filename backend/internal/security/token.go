// Package security holds the cryptographic primitives: token minting and
// validation, secret encryption, and private-key parsing.
package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// TokenManager issues and validates access tokens. Access tokens are signed JWTs; refresh tokens are opaque random strings whose hash is the only thing stored.
type TokenManager struct {
	secret        []byte
	issuer        string
	accessExpire  time.Duration
	refreshExpire time.Duration
}

// AccessClaims is the payload of an access token. TokenVersion is compared against the database so a forced logout invalidates tokens that have not expired yet. TenantID is the tenant the token was issued for; zero means the platform domain.
// SessionID (sid) is the sys_refresh_token row id for the login that minted this access token; used to mark the current session in 令牌列表 without relying on the refresh cookie reaching /api/system/*.
// ImpersonationID (imp) is the sys_tenant_impersonation row a platform
// impersonation token is bound to (AUDIT-TENANT-004). Non-zero makes the
// tenant resolve re-check the grant on every request, so revoking the row
// cuts the token off immediately instead of letting it run out the clock.
type AccessClaims struct {
	UserID          uint64 `json:"uid"`
	Username        string `json:"username"`
	TokenVersion    int64  `json:"tv"`
	TenantID        uint64 `json:"tid"`
	SessionID       uint64 `json:"sid,omitempty"`
	ImpersonationID uint64 `json:"imp,omitempty"`
	jwt.RegisteredClaims
}

// Pair is a freshly minted access/refresh pair together with the values the caller has to persist.
type Pair struct {
	AccessToken      string
	RefreshToken     string
	RefreshHash      string
	RefreshFamilyID  string
	AccessExpiresAt  time.Time
	RefreshExpiresAt time.Time
}

// NewTokenManager builds a manager from the configured secret, issuer and lifetimes.
func NewTokenManager(secret, issuer string, accessExpireSeconds, refreshExpireSeconds int64) *TokenManager {
	return &TokenManager{
		secret:        []byte(secret),
		issuer:        issuer,
		accessExpire:  time.Duration(accessExpireSeconds) * time.Second,
		refreshExpire: time.Duration(refreshExpireSeconds) * time.Second,
	}
}

// Issue mints an access token and a refresh token. tenantID is written as tid.
// sessionID is the refresh-token row id (0 when the row is not inserted yet —
// callers should re-mint access via IssueAccess after SaveRefreshToken).
// The refresh token is returned in clear exactly once; only its hash is meant to be stored.
func (m *TokenManager) Issue(userID uint64, username string, tokenVersion int64, tenantID, sessionID uint64) (Pair, error) {
	now := time.Now()
	accessExpiresAt := now.Add(m.accessExpire)
	accessToken, err := m.signAccess(userID, username, tokenVersion, tenantID, sessionID, 0, accessExpiresAt, now)
	if err != nil {
		return Pair{}, err
	}

	refreshToken, err := randomToken(48)
	if err != nil {
		return Pair{}, err
	}
	return Pair{
		AccessToken:      accessToken,
		RefreshToken:     refreshToken,
		RefreshHash:      HashOpaqueToken(refreshToken),
		RefreshFamilyID:  uuid.NewString(),
		AccessExpiresAt:  accessExpiresAt,
		RefreshExpiresAt: now.Add(m.refreshExpire),
	}, nil
}

// IssueAccess mints an access token that expires after ttl and has no refresh
// token. ttl <= 0 uses the manager's configured access lifetime. tenantID is
// written as tid. sessionID is embedded as sid (0 omits / means none).
func (m *TokenManager) IssueAccess(userID uint64, username string, tokenVersion int64, tenantID uint64, ttl time.Duration, sessionID uint64) (string, time.Time, error) {
	return m.issueAccess(userID, username, tokenVersion, tenantID, ttl, sessionID, 0)
}

// IssueImpersonatedAccess mints an access token bound to a sys_tenant_impersonation
// row (AUDIT-TENANT-004). The tenant resolve re-checks the grant on every
// request, so ending the row ends the token's reach immediately.
func (m *TokenManager) IssueImpersonatedAccess(userID uint64, username string, tokenVersion int64, tenantID uint64, ttl time.Duration, impersonationID uint64) (string, time.Time, error) {
	return m.issueAccess(userID, username, tokenVersion, tenantID, ttl, 0, impersonationID)
}

func (m *TokenManager) issueAccess(userID uint64, username string, tokenVersion int64, tenantID uint64, ttl time.Duration, sessionID, impersonationID uint64) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = m.accessExpire
	}
	now := time.Now()
	expiresAt := now.Add(ttl)
	accessToken, err := m.signAccess(userID, username, tokenVersion, tenantID, sessionID, impersonationID, expiresAt, now)
	if err != nil {
		return "", time.Time{}, err
	}
	return accessToken, expiresAt, nil
}

func (m *TokenManager) signAccess(userID uint64, username string, tokenVersion int64, tenantID, sessionID, impersonationID uint64, expiresAt, now time.Time) (string, error) {
	claims := AccessClaims{
		UserID:          userID,
		Username:        username,
		TokenVersion:    tokenVersion,
		TenantID:        tenantID,
		SessionID:       sessionID,
		ImpersonationID: impersonationID,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   fmt.Sprintf("%d", userID),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
			ID:        uuid.NewString(),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.secret)
}

// ValidateAccess parses and verifies an access token, rejecting a wrong issuer or a signing method other than HS256.
func (m *TokenManager) ValidateAccess(value string) (AccessClaims, error) {
	claims := AccessClaims{}
	token, err := jwt.ParseWithClaims(value, &claims, func(token *jwt.Token) (any, error) {
		return m.secret, nil
	}, jwt.WithIssuer(m.issuer), jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !token.Valid {
		return AccessClaims{}, fmt.Errorf("invalid access token: %w", err)
	}
	return claims, nil
}

// HashOpaqueToken is the one-way hash used for every opaque token, so a database leak does not leak usable tokens.
func HashOpaqueToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomToken(size int) (string, error) {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
