package httpapi

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"dragz-admin/backend/internal/store"
)

// JWKS-backed id_token verification (Apple). The generic OAuth2 branch only
// reads userinfo over TLS, which proves nothing about who issued the token;
// providers that return an id_token must have its signature, issuer, audience,
// expiry and nonce checked before the claims are trusted.

var oidcJWKSCache sync.Map // jwks_uri -> cachedJWKS

const oidcCacheTTL = time.Hour

type jsonWebKeySet struct {
	Keys []jsonWebKey `json:"keys"`
}

type jsonWebKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func fetchJWKS(ctx context.Context, jwksURI string, allowPrivate bool) (jsonWebKeySet, error) {
	jwksURI = strings.TrimSpace(jwksURI)
	if jwksURI == "" {
		return jsonWebKeySet{}, errors.New("jwks uri is empty")
	}
	if cached, ok := oidcJWKSCache.Load(jwksURI); ok {
		entry := cached.(cachedJWKS)
		if time.Now().Before(entry.expires) {
			return entry.set, nil
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return jsonWebKeySet{}, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := oauthHTTPClient(allowPrivate).Do(request)
	if err != nil {
		return jsonWebKeySet{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return jsonWebKeySet{}, fmt.Errorf("jwks endpoint returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 512*1024))
	if err != nil {
		return jsonWebKeySet{}, err
	}
	var set jsonWebKeySet
	if err := json.Unmarshal(body, &set); err != nil {
		return jsonWebKeySet{}, err
	}
	if len(set.Keys) == 0 {
		return jsonWebKeySet{}, errors.New("jwks has no keys")
	}
	oidcJWKSCache.Store(jwksURI, cachedJWKS{set: set, expires: time.Now().Add(oidcCacheTTL)})
	return set, nil
}

type cachedJWKS struct {
	set     jsonWebKeySet
	expires time.Time
}

func jwkPublicKey(key jsonWebKey) (crypto.PublicKey, error) {
	switch key.Kty {
	case "RSA":
		nBytes, err := base64.RawURLEncoding.DecodeString(key.N)
		if err != nil {
			return nil, err
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(key.E)
		if err != nil {
			return nil, err
		}
		e := 0
		for _, b := range eBytes {
			e = e<<8 | int(b)
		}
		if e < 3 || len(nBytes) == 0 {
			return nil, errors.New("invalid RSA JWK")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: e}, nil
	case "EC":
		var curve elliptic.Curve
		switch key.Crv {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, errors.New("unsupported EC curve")
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(key.X)
		if err != nil {
			return nil, err
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(key.Y)
		if err != nil {
			return nil, err
		}
		x, y := new(big.Int).SetBytes(xBytes), new(big.Int).SetBytes(yBytes)
		if !curve.IsOnCurve(x, y) {
			return nil, errors.New("EC JWK is not on curve")
		}
		return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, nil
	case "OKP":
		if key.Crv != "Ed25519" {
			return nil, errors.New("unsupported OKP curve")
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(key.X)
		if err != nil {
			return nil, err
		}
		if len(xBytes) != ed25519.PublicKeySize {
			return nil, errors.New("invalid Ed25519 JWK")
		}
		return ed25519.PublicKey(xBytes), nil
	default:
		return nil, errors.New("unsupported JWK key type")
	}
}

var oidcAllowedMethods = []string{
	"RS256", "RS384", "RS512", "PS256", "PS384", "PS512",
	"ES256", "ES384", "ES512", "EdDSA",
}

// verifyIDToken checks the signature against the provider's JWKS and enforces
// issuer, audience, expiry and nonce. Any failure is fatal: callers must not
// fall back to unverified claims.
func verifyIDToken(ctx context.Context, rawToken, issuer, clientID, jwksURI, expectedNonce string, allowPrivate bool) (map[string]any, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil, errors.New("id_token is missing")
	}
	if jwksURI == "" {
		return nil, errors.New("jwks uri is not configured")
	}
	keys, err := fetchJWKS(ctx, jwksURI, allowPrivate)
	if err != nil {
		return nil, err
	}
	keyFunc := func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		for _, candidate := range keys.Keys {
			if candidate.Use != "" && candidate.Use != "sig" {
				continue
			}
			if kid != "" && candidate.Kid != "" && candidate.Kid != kid {
				continue
			}
			if candidate.Alg != "" && candidate.Alg != token.Method.Alg() {
				continue
			}
			publicKey, err := jwkPublicKey(candidate)
			if err != nil {
				continue
			}
			return publicKey, nil
		}
		return nil, errors.New("no matching jwk for id_token")
	}
	options := []jwt.ParserOption{
		jwt.WithValidMethods(oidcAllowedMethods),
		jwt.WithAudience(clientID),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(60 * time.Second),
	}
	if issuer != "" {
		options = append(options, jwt.WithIssuer(issuer))
	}
	parsed, err := jwt.Parse(rawToken, keyFunc, options...)
	if err != nil || !parsed.Valid {
		if err == nil {
			err = errors.New("id_token is invalid")
		}
		return nil, err
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errors.New("id_token claims are invalid")
	}
	if expectedNonce != "" {
		actual, _ := claims["nonce"].(string)
		if subtle.ConstantTimeCompare([]byte(actual), []byte(expectedNonce)) != 1 {
			return nil, errors.New("id_token nonce mismatch")
		}
	}
	// OIDC Core §3.1.3.7: when azp is present it must equal the client id.
	if azp, _ := claims["azp"].(string); azp != "" && azp != clientID {
		return nil, errors.New("id_token azp mismatch")
	}
	return map[string]any(claims), nil
}

// profileFromClaims maps verified id_token claims onto the normalised profile.
// email/phone are only kept when the provider marks them verified.
func profileFromClaims(claims map[string]any) store.ExternalProfile {
	profile := store.ExternalProfile{
		ExternalUserID: firstString(claims, "sub"),
		Username:       firstString(claims, "preferred_username", "username", "email"),
		Nickname:       firstString(claims, "name", "nickname"),
		Avatar:         firstString(claims, "picture"),
	}
	if verified, ok := claims["email_verified"].(bool); ok && verified {
		profile.Email = firstString(claims, "email")
		profile.EmailVerified = profile.Email != ""
	}
	if verified, ok := claims["phone_number_verified"].(bool); ok && verified {
		profile.Mobile = firstString(claims, "phone_number", "mobile")
		profile.MobileVerified = profile.Mobile != ""
	}
	return profile
}
