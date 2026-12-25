package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/store"
)

// oauthProviderTestCheck is one probe result returned by the "test connection"
// button on the auth-provider page. Key is a stable i18n label; Detail carries
// technical context (HTTP status, error text, discovered endpoint).
type oauthProviderTestCheck struct {
	Key    string `json:"key"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// testAuthProviderHandler runs non-destructive connectivity checks against a
// saved provider: credential shape, endpoint URL policy and endpoint
// reachability. It never exchanges a user code, so it cannot verify the client
// secret against the provider.
func testAuthProviderHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_id_invalid")
			return
		}
		providers, err := ctx.Auth.ListAuthProviders(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_provider_list_failed")
			return
		}
		var provider *store.AuthProvider
		for i := range providers {
			if providers[i].ID == id {
				candidate := providers[i]
				provider = &candidate
				break
			}
		}
		if provider == nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.oauth_provider_unavailable")
			return
		}
		if provider.UserType == "member" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_member_test")
			return
		}
		// A step query (or JSON body) runs exactly one probe so the caller can
		// paint a check or a cross as soon as that probe finishes.
		var requested struct {
			Check string `json:"check"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&requested)
		}
		step := strings.TrimSpace(requested.Check)
		if step == "" {
			step = strings.TrimSpace(r.URL.Query().Get("check"))
		}
		if step != "" {
			check, validStep := runOAuthProviderCheck(
				r.Context(), *provider, ctx.Secrets.Decrypt, ctx.Config.AllowDevSecrets, step,
			)
			if !validStep {
				fail(w, r, http.StatusBadRequest, 40002, "errors.oauth_provider_check_invalid")
				return
			}
			ok(w, r, map[string]any{"ok": check.OK, "checks": []oauthProviderTestCheck{check}})
			return
		}
		checks := runOAuthProviderChecks(r.Context(), *provider, ctx.Secrets.Decrypt, ctx.Config.AllowDevSecrets)
		allOK := true
		for _, check := range checks {
			if !check.OK {
				allOK = false
			}
		}
		ok(w, r, map[string]any{"ok": allOK, "checks": checks})
	}
}

var oauthProviderCheckKeys = []string{"credentials", "endpoints", "reachability"}

// runOAuthProviderChecks keeps the all-in-one response for callers that do not
// ask for a specific step. The UI now requests one check at a time so each
// result can be shown as soon as it finishes.
func runOAuthProviderChecks(ctx context.Context, provider store.AuthProvider, decrypt func(string) (string, error), allowPrivate bool) []oauthProviderTestCheck {
	checks := make([]oauthProviderTestCheck, 0, len(oauthProviderCheckKeys))
	for _, key := range oauthProviderCheckKeys {
		check, _ := runOAuthProviderCheck(ctx, provider, decrypt, allowPrivate, key)
		checks = append(checks, check)
	}
	return checks
}

func runOAuthProviderCheck(ctx context.Context, provider store.AuthProvider, decrypt func(string) (string, error), allowPrivate bool, key string) (oauthProviderTestCheck, bool) {
	result := oauthProviderTestCheck{Key: key, OK: true}

	switch key {
	case "credentials":
		// Credential shape: client id present, secret decryptable and non-empty,
		// plus the type-specific requirements (WeCom agent id, Apple key JSON).
		secret, secretErr := decrypt(provider.ClientSecret)
		result.OK = strings.TrimSpace(provider.ClientID) != "" && secretErr == nil && strings.TrimSpace(secret) != ""
		switch {
		case strings.TrimSpace(provider.ClientID) == "":
			result.Detail = "clientId is empty"
		case secretErr != nil || strings.TrimSpace(secret) == "":
			result.Detail = "clientSecret is empty or cannot be decrypted"
		case provider.ProviderType == "wecom" && strings.TrimSpace(provider.AgentID) == "":
			result.OK, result.Detail = false, "agentId is required for wecom"
		case provider.ProviderType == "apple":
			if _, err := appleClientSecret(provider.ClientID, secret); err != nil {
				result.OK, result.Detail = false, err.Error()
			}
		}
	case "endpoints":
		// Endpoint URL policy (HTTPS + public host outside local dev).
		for _, endpoint := range []struct {
			name  string
			value string
		}{
			{"authorizationUrl", provider.AuthorizationURL},
			{"tokenUrl", provider.TokenURL},
			{"userInfoUrl", provider.UserInfoURL},
			{"callbackUrl", provider.CallbackURL},
		} {
			if strings.TrimSpace(endpoint.value) != "" && !validOAuthURL(endpoint.value, allowPrivate) {
				result.OK, result.Detail = false, fmt.Sprintf("%s is not an allowed URL", endpoint.name)
				break
			}
		}
	case "reachability":
		// Probe the effective authorize + token endpoints.
		defaults, _ := defaultEndpointsFor(provider.ProviderType)
		targets := []string{
			endpointOr(provider.AuthorizationURL, defaults.AuthorizeURL),
			endpointOr(provider.TokenURL, defaults.TokenURL),
		}
		for _, target := range targets {
			if strings.TrimSpace(target) == "" {
				continue
			}
			if passed, probeDetail := probeOAuthEndpoint(ctx, target, allowPrivate); !passed {
				result.OK, result.Detail = false, probeDetail
				break
			}
		}
	default:
		return oauthProviderTestCheck{}, false
	}
	return result, true
}

// probeOAuthEndpoint issues an unauthenticated GET and treats any HTTP status
// below 500 as reachable: token endpoints routinely answer 400/401/405 to a
// bare GET, which still proves DNS, TLS and routing work.
func probeOAuthEndpoint(ctx context.Context, target string, allowPrivate bool) (bool, string) {
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(probeCtx, http.MethodGet, target, nil)
	if err != nil {
		return false, err.Error()
	}
	request.Header.Set("Accept", "application/json")
	response, err := oauthHTTPClient(allowPrivate).Do(request)
	if err != nil {
		return false, err.Error()
	}
	defer response.Body.Close()
	if response.StatusCode >= 500 {
		return false, fmt.Sprintf("HTTP %d", response.StatusCode)
	}
	return true, fmt.Sprintf("HTTP %d", response.StatusCode)
}
