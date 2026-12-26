package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/store"
)

type oauthState struct {
	ProviderID uint64 `json:"providerId"`
	State      string `json:"state"`
	Nonce      string `json:"nonce"`
	Verifier   string `json:"verifier"`
	ReturnPath string `json:"returnPath"`
	// BindUserID is set when the flow starts from a signed-in session (the
	// personal center's "bind" action). The encrypted state lets the callback
	// bind the external identity straight to that account, no re-login needed.
	BindUserID uint64 `json:"bindUserId,omitempty"`
	ExpiresAt  int64  `json:"expiresAt"`
}

type oauthExchangeRequest struct {
	Code string `json:"code"`
}

// oauthExchangeIdentity describes who signed in so the callback result page
// can confirm "this social identity signs in as that local account" before the
// visitor returns to the app.
type oauthExchangeIdentity struct {
	ProviderType     string `json:"providerType"`
	ExternalUsername string `json:"externalUsername,omitempty"`
	ExternalEmail    string `json:"externalEmail,omitempty"`
	ExternalUserID   string `json:"externalUserId,omitempty"`
	Username         string `json:"username"`
	Nickname         string `json:"nickname,omitempty"`
}

// oauthExchangeResponse embeds tokenResponse so the token fields stay at the
// top level of the payload cached for exchangeOAuthHandler.
type oauthExchangeResponse struct {
	tokenResponse
	Identity oauthExchangeIdentity `json:"identity"`
}

type oauthTokenResponse struct {
	AccessToken string
	IDToken     string
	TokenType   string
}

func publicAuthProvidersHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.PublicAuthProviders(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_methods_load_failed")
			return
		}
		ok(w, r, items)
	}
}

func startOAuthHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		providerID, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_id_invalid")
			return
		}
		provider, err := ctx.Auth.ActiveAuthProvider(r.Context(), providerID)
		if err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.oauth_provider_unavailable")
			return
		}
		returnPath := safeReturnPath(r.URL.Query().Get("returnPath"))
		// A signed-in session starting the flow means the user is binding the
		// external identity to their own account (personal center). Carry the
		// user ID inside the encrypted state so the callback can bind directly
		// instead of bouncing through the credentials "bind and sign in" page.
		bindUserID, _ := optionalCurrentUserID(ctx, r)
		state := uuid.NewString()
		nonce := uuid.NewString()
		verifier := strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")
		challengeHash := sha256.Sum256([]byte(verifier))
		challenge := base64.RawURLEncoding.EncodeToString(challengeHash[:])
		statePayload := oauthState{
			ProviderID: providerID, State: state, Nonce: nonce, Verifier: verifier,
			ReturnPath: returnPath, BindUserID: bindUserID,
			ExpiresAt: time.Now().Add(10 * time.Minute).Unix(),
		}
		cookieValue, err := encodeOAuthState(ctx, statePayload)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_state_create_failed")
			return
		}
		// The state is also kept server-side so POST callbacks (Apple's
		// response_mode=form_post) still work when a SameSite=Lax cookie is
		// not attached to the cross-site POST.
		if payload, marshalErr := json.Marshal(statePayload); marshalErr == nil {
			_ = ctx.Cache.SetexCtx(r.Context(), oauthStateKey(state), string(payload), 600)
		}
		sameSite := http.SameSiteLaxMode
		if provider.ProviderType == "apple" && ctx.Config.CookieSecure {
			sameSite = http.SameSiteNoneMode
		}
		http.SetCookie(w, &http.Cookie{
			Name: oauthStateCookieName(providerID), Value: cookieValue,
			Path: fmt.Sprintf("/api/auth/oauth/%d/callback", providerID), MaxAge: 600,
			HttpOnly: true, Secure: ctx.Config.CookieSecure, SameSite: sameSite,
		})
		authorizationURL, err := buildOAuthAuthorizeURL(provider, state, challenge, nonce)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_authorize_url_invalid")
			return
		}
		ok(w, r, map[string]string{"authorizationUrl": authorizationURL})
	}
}

func oauthCallbackHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		providerID, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_id_invalid")
			return
		}
		// Apple posts the authorization response back as a form
		// (response_mode=form_post); every other provider uses GET query.
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			_ = r.ParseForm()
		}
		stateParam := r.FormValue("state")
		state, stateErr := consumeOAuthState(ctx, r, providerID, stateParam)
		clearOAuthStateCookie(w, ctx, providerID)
		if stateErr != nil || subtle.ConstantTimeCompare([]byte(state.State), []byte(stateParam)) != 1 || time.Now().Unix() > state.ExpiresAt {
			fail(w, r, http.StatusUnauthorized, 40110, "errors.oauth_state_invalid")
			return
		}
		if strings.TrimSpace(r.FormValue("error")) != "" {
			fail(w, r, http.StatusUnauthorized, 40111, "errors.oauth_authorize_failed")
			return
		}
		code := strings.TrimSpace(r.FormValue("code"))
		if code == "" {
			fail(w, r, http.StatusBadRequest, 40002, "errors.oauth_code_required")
			return
		}
		provider, err := ctx.Auth.ActiveAuthProvider(r.Context(), providerID)
		if err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.oauth_provider_unavailable")
			return
		}
		clientSecret, err := ctx.Secrets.Decrypt(provider.ClientSecret)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_secret_decrypt_failed")
			return
		}
		profile, err := fetchOAuthProfile(r.Context(), provider, clientSecret, code, state.Verifier, state.Nonce, r.FormValue("user"), ctx.Config.AllowDevSecrets)
		if err != nil {
			fail(w, r, http.StatusBadGateway, 50211, "errors.oauth_userinfo_failed")
			return
		}
		user, err := ctx.Auth.ResolveExternalUser(r.Context(), provider, profile)
		if err != nil || !user.Enabled {
			if errors.Is(err, store.ErrOAuthBindingRequired) && user.ID == 0 {
				if state.BindUserID != 0 {
					// Signed-in user binding from the personal center: the
					// encrypted state carries their account. Attach the external
					// identity straight to it — no credentials form, no second
					// login — then fall through to the normal session issuance.
					bindTarget, findErr := ctx.Auth.FindUserByID(r.Context(), state.BindUserID)
					if findErr != nil || !bindTarget.Enabled {
						fail(w, r, http.StatusForbidden, 40301, "errors.account_disabled")
						return
					}
					if bindErr := ctx.Auth.BindExternalIdentity(r.Context(), provider, profile, bindTarget.ID); bindErr != nil {
						reason := "oauth_audit.reason.bind_failed"
						switch {
						case errors.Is(bindErr, store.ErrOAuthIdentityTaken):
							reason = "oauth_audit.reason.identity_taken"
							fail(w, r, http.StatusConflict, 40901, "errors.oauth_identity_taken")
						case errors.Is(bindErr, store.ErrOAuthProviderBound):
							reason = "oauth_audit.reason.provider_bound"
							fail(w, r, http.StatusConflict, 40902, "errors.oauth_provider_bound")
						default:
							fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_identity_init_failed")
						}
						pid, ptype, pname := socialBindLogProvider(provider)
						recordSocialBindLog(ctx, r, store.SocialBindLogInput{
							Event: store.SocialBindLogBind, ProviderID: pid, ProviderType: ptype, ProviderName: pname,
							UserID: bindTarget.ID, Username: bindTarget.Username,
							ExternalUserID: profile.ExternalUserID, Success: false, FailureReason: reason,
						})
						return
					}
					pid, ptype, pname := socialBindLogProvider(provider)
					recordSocialBindLog(ctx, r, store.SocialBindLogInput{
						Event: store.SocialBindLogBind, ProviderID: pid, ProviderType: ptype, ProviderName: pname,
						UserID: bindTarget.ID, Username: bindTarget.Username,
						ExternalUserID: profile.ExternalUserID, Success: true,
					})
					user, err = bindTarget, nil
				} else {
					// Anonymous sign-in with an unbound identity leaves with a
					// one-time bind token; the bind page collects credentials.
					bindToken := uuid.NewString()
					payload, _ := json.Marshal(oauthBindState{
						ProviderID: providerID, Profile: profile, ReturnPath: state.ReturnPath,
					})
					if storeErr := ctx.Cache.SetexCtx(r.Context(), oauthBindKey(bindToken), string(payload), oauthBindTTL); storeErr == nil {
						_ = ctx.Auth.RecordOAuthLoginFailure(r.Context(), 0, profile.Username,
							"oauth:"+provider.ProviderType, "oauth_audit.reason.binding_required",
							clientIP(r), r.UserAgent())
						http.Redirect(w, r, addQueryValue(state.ReturnPath, "bindToken", bindToken), http.StatusFound)
						return
					}
				}
			}
			// Still unresolved (disabled account, resolve error, or a cache
			// write failure on the anonymous bind token) ends here as before.
			if err != nil || !user.Enabled {
				reason := "oauth_audit.reason.not_bound"
				switch {
				case user.ID != 0 && !user.Enabled:
					reason = "oauth_audit.reason.account_disabled"
				case err != nil && !errors.Is(err, store.ErrOAuthBindingRequired):
					reason = "oauth_audit.reason.resolve_failed"
				}
				_ = ctx.Auth.RecordOAuthLoginFailure(r.Context(), 0, profile.Username,
					"oauth:"+provider.ProviderType, reason, clientIP(r), r.UserAgent())
				fail(w, r, http.StatusForbidden, 40310, "errors.oauth_not_bound")
				return
			}
		}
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
		touchTenantLastUsed(ctx, r.Context(), user.ID, tenantID)
		exchangeCode := uuid.NewString()
		payload, _ := json.Marshal(oauthExchangeResponse{
			tokenResponse: pairResponse(ctx, pair),
			Identity: oauthExchangeIdentity{
				ProviderType:     provider.ProviderType,
				ExternalUsername: profile.Username,
				ExternalEmail:    profile.Email,
				ExternalUserID:   profile.ExternalUserID,
				Username:         user.Username,
				Nickname:         user.Nickname,
			},
		})
		if err := ctx.Cache.SetexCtx(r.Context(), "oauth:exchange:"+exchangeCode, string(payload), 60); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_result_store_failed")
			return
		}
		writeRefreshCookie(w, ctx, pair.RefreshToken)
		redirectURL := addQueryValue(state.ReturnPath, "code", exchangeCode)
		http.Redirect(w, r, redirectURL, http.StatusFound)
	}
}

func exchangeOAuthHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req oauthExchangeRequest
		if !decode(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.Code) == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_exchange_code_required")
			return
		}
		payload, err := ctx.Cache.GetDelCtx(r.Context(), "oauth:exchange:"+strings.TrimSpace(req.Code))
		if err != nil || payload == "" {
			fail(w, r, http.StatusUnauthorized, 40112, "errors.oauth_exchange_invalid")
			return
		}
		var response oauthExchangeResponse
		if json.Unmarshal([]byte(payload), &response) != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_result_read_failed")
			return
		}
		ok(w, r, response)
	}
}

func exchangeOAuthCode(ctx context.Context, provider store.AuthProvider, tokenURL, secret, code, verifier string, allowPrivate bool) (oauthTokenResponse, error) {
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {provider.CallbackURL}, "client_id": {provider.ClientID},
		"client_secret": {secret}, "code_verifier": {verifier},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return oauthTokenResponse{}, err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Accept", "application/json")
	response, err := oauthHTTPClient(allowPrivate).Do(request)
	if err != nil {
		return oauthTokenResponse{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024))
	if err != nil || response.StatusCode < 200 || response.StatusCode >= 300 {
		return oauthTokenResponse{}, errors.New("oauth token endpoint rejected request")
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
		TokenType   string `json:"token_type"`
	}
	if json.Unmarshal(body, &payload) == nil && (payload.AccessToken != "" || payload.IDToken != "") {
		return oauthTokenResponse{AccessToken: payload.AccessToken, IDToken: payload.IDToken, TokenType: payload.TokenType}, nil
	}
	values, err := url.ParseQuery(string(body))
	if err != nil || (values.Get("access_token") == "" && values.Get("id_token") == "") {
		return oauthTokenResponse{}, errors.New("oauth access token is missing")
	}
	return oauthTokenResponse{AccessToken: values.Get("access_token"), IDToken: values.Get("id_token"), TokenType: values.Get("token_type")}, nil
}

// boolTrue reports whether a JSON claim is literally the boolean true. Missing
// claims and non-boolean values count as unverified.
func boolTrue(value any) bool {
	flag, ok := value.(bool)
	return ok && flag
}

func fetchExternalProfile(ctx context.Context, provider store.AuthProvider, userInfoURL, accessToken string, allowPrivate bool) (store.ExternalProfile, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoURL, nil)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set("Accept", "application/json")
	response, err := oauthHTTPClient(allowPrivate).Do(request)
	if err != nil {
		return store.ExternalProfile{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024))
	if err != nil || response.StatusCode < 200 || response.StatusCode >= 300 {
		return store.ExternalProfile{}, errors.New("oauth userinfo endpoint rejected request")
	}
	var values map[string]any
	if json.Unmarshal(body, &values) != nil {
		return store.ExternalProfile{}, errors.New("oauth userinfo is not JSON")
	}
	externalID := firstString(values, "sub", "id", "user_id")
	if externalID == "" {
		return store.ExternalProfile{}, errors.New("oauth userinfo has no stable identifier")
	}
	// Email and mobile are only trusted when the provider explicitly marks
	// them verified. An absent email_verified is NOT verification.
	email := firstString(values, "email")
	emailVerified := boolTrue(values["email_verified"])
	if provider.ProviderType == "gitlab" && email != "" && firstString(values, "confirmed_at") != "" {
		emailVerified = true
	}
	if !emailVerified {
		email = ""
	}
	if provider.ProviderType == "github" && !emailVerified {
		// GitHub's /user omits the verified flag; the dedicated emails
		// endpoint is the authoritative source for a verified address.
		if verifiedEmail, emailErr := fetchGitHubVerifiedEmail(ctx, userInfoURL, accessToken, allowPrivate); emailErr == nil && verifiedEmail != "" {
			email, emailVerified = verifiedEmail, true
		}
	}
	mobile := firstString(values, "phone_number", "mobile")
	mobileVerified := boolTrue(values["phone_number_verified"])
	if !mobileVerified {
		mobile = ""
	}
	raw := string(body)
	if len(raw) > 32*1024 {
		raw = raw[:32*1024]
	}
	return store.ExternalProfile{
		ExternalUserID: externalID, Username: firstString(values, "preferred_username", "login", "username"),
		Nickname: firstString(values, "name", "nickname", "display_name"), Email: email, EmailVerified: emailVerified,
		Mobile: mobile, MobileVerified: mobileVerified,
		Avatar: firstString(values, "picture", "avatar_url"), RawJSON: raw,
	}, nil
}

// fetchGitHubVerifiedEmail reads {userinfo}/emails and returns the primary
// verified address (or the first verified one). Requires the user:email scope.
// Deriving the URL from userinfo keeps GitHub Enterprise Server working.
func fetchGitHubVerifiedEmail(ctx context.Context, userInfoURL, accessToken string, allowPrivate bool) (string, error) {
	target := strings.TrimRight(strings.TrimSpace(userInfoURL), "/")
	if target == "" {
		target = gitHubUserinfoDefault
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target+"/emails", nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set("Accept", "application/vnd.github+json")
	response, err := oauthHTTPClient(allowPrivate).Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", errors.New("github emails endpoint rejected request")
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 256*1024)).Decode(&emails); err != nil {
		return "", err
	}
	fallback := ""
	for _, item := range emails {
		if !item.Verified || strings.TrimSpace(item.Email) == "" {
			continue
		}
		if item.Primary {
			return strings.TrimSpace(item.Email), nil
		}
		if fallback == "" {
			fallback = strings.TrimSpace(item.Email)
		}
	}
	return fallback, nil
}

func firstString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, exists := values[key]; exists && value != nil {
			switch typed := value.(type) {
			case string:
				if strings.TrimSpace(typed) != "" {
					return strings.TrimSpace(typed)
				}
			case float64:
				return strconv.FormatInt(int64(typed), 10)
			}
		}
	}
	return ""
}

// oauthHTTPClient returns the outbound client for token/userinfo/discovery
// calls. Unless allowPrivate is set (local development), the dialer resolves
// the host once and refuses non-public addresses, so an operator-supplied URL
// cannot be pointed at loopback, RFC1918 or cloud metadata endpoints.
func oauthHTTPClient(allowPrivate bool) *http.Client {
	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 10 * time.Second,
	}
	if !allowPrivate {
		base := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
		transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, errors.New("oauth endpoint has no address")
			}
			for _, ip := range ips {
				if !isPublicIP(ip.IP) {
					return nil, errors.New("oauth endpoint resolves to a non-public address")
				}
			}
			var lastErr error
			for _, ip := range ips {
				conn, err := base.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		}
	}
	return &http.Client{Timeout: 15 * time.Second, Transport: transport}
}

func encodeOAuthState(ctx *app.Context, state oauthState) (string, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	encrypted, err := ctx.Secrets.Encrypt(string(payload))
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString([]byte(encrypted)), nil
}

func oauthStateKey(state string) string {
	return "oauth:state:" + state
}

func readOAuthState(ctx *app.Context, r *http.Request, providerID uint64) (oauthState, error) {
	cookie, err := r.Cookie(oauthStateCookieName(providerID))
	if err != nil {
		return oauthState{}, err
	}
	encrypted, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return oauthState{}, err
	}
	payload, err := ctx.Secrets.Decrypt(string(encrypted))
	if err != nil {
		return oauthState{}, err
	}
	var state oauthState
	if err := json.Unmarshal([]byte(payload), &state); err != nil || state.ProviderID != providerID {
		return oauthState{}, errors.New("oauth state is invalid")
	}
	return state, nil
}

// consumeOAuthState validates the callback's state. The encrypted cookie is
// the primary source (it binds the flow to this browser); when a POST callback
// arrives without it (Apple form_post on an insecure dev origin), the
// server-side Redis copy is the fallback. Both are single-use.
func consumeOAuthState(ctx *app.Context, r *http.Request, providerID uint64, stateParam string) (oauthState, error) {
	if _, cookieErr := r.Cookie(oauthStateCookieName(providerID)); cookieErr == nil {
		state, err := readOAuthState(ctx, r, providerID)
		if err != nil {
			return oauthState{}, err
		}
		_, _ = ctx.Cache.GetDelCtx(r.Context(), oauthStateKey(state.State))
		return state, nil
	}
	if r.Method != http.MethodPost || strings.TrimSpace(stateParam) == "" {
		return oauthState{}, errors.New("oauth state cookie is missing")
	}
	payload, err := ctx.Cache.GetDelCtx(r.Context(), oauthStateKey(stateParam))
	if err != nil || payload == "" {
		return oauthState{}, errors.New("oauth state is missing or expired")
	}
	var state oauthState
	if err := json.Unmarshal([]byte(payload), &state); err != nil || state.ProviderID != providerID {
		return oauthState{}, errors.New("oauth state is invalid")
	}
	return state, nil
}

func clearOAuthStateCookie(w http.ResponseWriter, ctx *app.Context, providerID uint64) {
	http.SetCookie(w, &http.Cookie{
		Name: oauthStateCookieName(providerID), Value: "", Path: fmt.Sprintf("/api/auth/oauth/%d/callback", providerID),
		MaxAge: -1, Expires: time.Unix(1, 0), HttpOnly: true,
		Secure: ctx.Config.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func oauthStateCookieName(providerID uint64) string {
	return fmt.Sprintf("ua_oauth_state_%d", providerID)
}

func safeReturnPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return "/auth/oauth-callback"
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.IsAbs() || parsed.Host != "" {
		return "/auth/oauth-callback"
	}
	return value
}

func addQueryValue(rawURL, key, value string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "/auth/oauth-callback?code=" + url.QueryEscape(value)
	}
	query := parsed.Query()
	query.Set(key, value)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}
