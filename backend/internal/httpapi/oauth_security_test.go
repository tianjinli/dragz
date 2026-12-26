package httpapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"dragz-admin/backend/internal/store"
)

func TestProfileFromClaimsRequiresExplicitVerification(t *testing.T) {
	base := map[string]any{"sub": "u-1", "email": "a@example.com", "phone_number": "+8613800000000"}

	// Absent flags: nothing may be treated as verified.
	unverified := profileFromClaims(base)
	if unverified.EmailVerified || unverified.Email != "" || unverified.MobileVerified || unverified.Mobile != "" {
		t.Fatalf("unverified claims leaked into profile: %+v", unverified)
	}

	// Non-boolean truthy values are not verification.
	stringFlag := profileFromClaims(map[string]any{"sub": "u-1", "email": "a@example.com", "email_verified": "true"})
	if stringFlag.EmailVerified || stringFlag.Email != "" {
		t.Fatalf("string email_verified must not count: %+v", stringFlag)
	}

	verified := profileFromClaims(map[string]any{
		"sub": "u-1", "email": "a@example.com", "email_verified": true,
		"phone_number": "+8613800000000", "phone_number_verified": true,
	})
	if !verified.EmailVerified || verified.Email != "a@example.com" || !verified.MobileVerified {
		t.Fatalf("verified claims were dropped: %+v", verified)
	}
}

func TestBuildOAuthAuthorizeURL(t *testing.T) {
	provider := func(providerType string) store.AuthProvider {
		return store.AuthProvider{
			ProviderType: providerType, ClientID: "client-1", AgentID: "agent-9",
			CallbackURL: "https://admin.example.com/api/auth/oauth/1/callback",
		}
	}

	googleURL, err := buildOAuthAuthorizeURL(provider("google"), "state-1", "challenge-1", "nonce-1")
	if err != nil {
		t.Fatalf("google authorize url: %v", err)
	}
	googleQuery, _ := url.Parse(googleURL)
	if googleQuery.Query().Get("nonce") != "nonce-1" ||
		googleQuery.Query().Get("code_challenge_method") != "S256" ||
		googleQuery.Query().Get("scope") != googleScopeDefault {
		t.Fatalf("google authorize url missing nonce/PKCE/default scope: %s", googleURL)
	}

	appleURL, err := buildOAuthAuthorizeURL(provider("apple"), "state-1", "challenge-1", "nonce-1")
	if err != nil {
		t.Fatalf("apple authorize url: %v", err)
	}
	appleQuery, _ := url.Parse(appleURL)
	if appleQuery.Query().Get("response_mode") != "form_post" || appleQuery.Query().Get("nonce") != "nonce-1" {
		t.Fatalf("apple authorize url missing form_post/nonce: %s", appleURL)
	}

	wecomURL, err := buildOAuthAuthorizeURL(provider("wecom"), "state-1", "challenge-1", "nonce-1")
	if err != nil {
		t.Fatalf("wecom authorize url: %v", err)
	}
	wecomQuery, _ := url.Parse(wecomURL)
	if wecomQuery.Query().Get("agentid") != "agent-9" || wecomQuery.Query().Get("login_type") != "CorpApp" {
		t.Fatalf("wecom authorize url missing agentid/login_type: %s", wecomURL)
	}

	githubURL, err := buildOAuthAuthorizeURL(provider("github"), "state-1", "challenge-1", "nonce-1")
	if err != nil {
		t.Fatalf("github authorize url: %v", err)
	}
	githubQuery, _ := url.Parse(githubURL)
	if githubQuery.Query().Get("code_challenge_method") != "S256" || githubQuery.Query().Get("scope") != gitHubScopeDefault {
		t.Fatalf("github authorize url missing PKCE/default scope: %s", githubURL)
	}
}

func TestVerifyIDToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	kid := "test-key"
	jwks := map[string]any{"keys": []map[string]any{{
		"kty": "RSA", "kid": kid, "use": "sig", "alg": "RS256",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jwks)
	}))
	defer server.Close()

	sign := func(claims jwt.MapClaims) string {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = kid
		signed, signErr := token.SignedString(key)
		if signErr != nil {
			t.Fatalf("sign token: %v", signErr)
		}
		return signed
	}
	validClaims := func() jwt.MapClaims {
		return jwt.MapClaims{
			"iss": "https://idp.example.com", "aud": "client-1", "sub": "user-1",
			"exp": time.Now().Add(time.Hour).Unix(), "nonce": "nonce-1",
		}
	}

	ctx := context.Background()
	if _, err := verifyIDToken(ctx, sign(validClaims()), "https://idp.example.com", "client-1", server.URL, "nonce-1", true); err != nil {
		t.Fatalf("valid id_token rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(jwt.MapClaims)
		nonce  string
	}{
		{name: "wrong nonce", mutate: func(c jwt.MapClaims) {}, nonce: "other-nonce"},
		{name: "wrong audience", mutate: func(c jwt.MapClaims) { c["aud"] = "other-client" }, nonce: "nonce-1"},
		{name: "wrong issuer", mutate: func(c jwt.MapClaims) { c["iss"] = "https://evil.example.com" }, nonce: "nonce-1"},
		{name: "expired", mutate: func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-10 * time.Minute).Unix() }, nonce: "nonce-1"},
		{name: "missing nonce", mutate: func(c jwt.MapClaims) { delete(c, "nonce") }, nonce: "nonce-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := validClaims()
			tc.mutate(claims)
			if _, err := verifyIDToken(ctx, sign(claims), "https://idp.example.com", "client-1", server.URL, tc.nonce, true); err == nil {
				t.Fatalf("expected id_token rejection for %s", tc.name)
			}
		})
	}

	// A token signed by a different key must be rejected.
	otherKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	forged := jwt.NewWithClaims(jwt.SigningMethodRS256, validClaims())
	forged.Header["kid"] = kid
	forgedToken, _ := forged.SignedString(otherKey)
	if _, err := verifyIDToken(ctx, forgedToken, "https://idp.example.com", "client-1", server.URL, "nonce-1", true); err == nil {
		t.Fatalf("forged signature was accepted")
	}
}

func TestAppleClientSecret(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ec key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	secret, err := json.Marshal(map[string]string{
		"teamId": "TEAM123456", "keyId": "KEY1234567", "privateKey": string(pemBytes),
	})
	if err != nil {
		t.Fatalf("marshal secret: %v", err)
	}
	signed, err := appleClientSecret("com.example.web", string(secret))
	if err != nil {
		t.Fatalf("apple client secret: %v", err)
	}
	parsed, err := jwt.Parse(signed, func(token *jwt.Token) (any, error) {
		if token.Method.Alg() != "ES256" || token.Header["kid"] != "KEY1234567" {
			t.Fatalf("unexpected header: alg=%s kid=%v", token.Method.Alg(), token.Header["kid"])
		}
		return &key.PublicKey, nil
	})
	if err != nil || !parsed.Valid {
		t.Fatalf("apple client secret did not verify: %v", err)
	}
	claims := parsed.Claims.(jwt.MapClaims)
	if claims["iss"] != "TEAM123456" || claims["sub"] != "com.example.web" || claims["aud"] != appleIssuer {
		t.Fatalf("unexpected apple claims: %v", claims)
	}

	if _, err := appleClientSecret("com.example.web", "not-json"); err == nil {
		t.Fatalf("non-JSON apple secret should be rejected")
	}
}

func TestDerivedCallbackURL(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "https://admin.example.com/api/system/auth-providers", nil)
	request.Host = "admin.example.com"
	if got := derivedCallbackURL(request, 7, "admin"); got != "https://admin.example.com/api/auth/oauth/7/callback" {
		t.Fatalf("derivedCallbackURL admin = %q", got)
	}
	if got := derivedCallbackURL(request, 7, "member"); got != "https://admin.example.com/api/member-portal/oauth/7/callback" {
		t.Fatalf("derivedCallbackURL member = %q", got)
	}
}

func TestOAuthExchangeResponseCarriesIdentity(t *testing.T) {
	payload, err := json.Marshal(oauthExchangeResponse{
		tokenResponse: tokenResponse{AccessToken: "tok", TokenType: "Bearer", ExpiresIn: 3600},
		Identity: oauthExchangeIdentity{
			ProviderType:     "github",
			ExternalUsername: "octocat",
			ExternalEmail:    "octo@example.com",
			ExternalUserID:   "u-1",
			Username:         "admin",
			Nickname:         "Admin",
		},
	})
	if err != nil {
		t.Fatalf("marshal exchange response: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("decode exchange response: %v", err)
	}
	if raw["accessToken"] != "tok" || raw["tokenType"] != "Bearer" {
		t.Fatalf("token fields must stay at top level: %s", payload)
	}
	identity, ok := raw["identity"].(map[string]any)
	if !ok {
		t.Fatalf("missing identity object: %s", payload)
	}
	if identity["providerType"] != "github" || identity["externalUsername"] != "octocat" ||
		identity["username"] != "admin" || identity["nickname"] != "Admin" ||
		identity["externalEmail"] != "octo@example.com" || identity["externalUserId"] != "u-1" {
		t.Fatalf("unexpected identity: %v", identity)
	}

	// Cached payloads written before this field existed still decode cleanly
	// (identity simply stays zero-valued).
	var legacy oauthExchangeResponse
	if err := json.Unmarshal([]byte(`{"accessToken":"old","tokenType":"Bearer"}`), &legacy); err != nil {
		t.Fatalf("decode legacy payload: %v", err)
	}
	if legacy.AccessToken != "old" || legacy.Identity.ProviderType != "" {
		t.Fatalf("legacy payload mis-decoded: %+v", legacy)
	}
}

func TestOAuthHTTPClientBlocksPrivateAddresses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	if _, err := oauthHTTPClient(false).Get(server.URL); err == nil {
		t.Fatalf("production client must refuse loopback addresses")
	}
	response, err := oauthHTTPClient(true).Get(server.URL)
	if err != nil {
		t.Fatalf("dev client should reach loopback: %v", err)
	}
	_ = response.Body.Close()
	if !strings.Contains(server.URL, "127.0.0.1") {
		t.Fatalf("unexpected test server address: %s", server.URL)
	}
}
