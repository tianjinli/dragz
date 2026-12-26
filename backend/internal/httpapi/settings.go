package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	pkgi18n "dragz-admin/backend/internal/pkg/i18n"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/internal/validation"
)

type updateConfigRequest struct {
	Value string `json:"value"`
}

type saveAuthProviderRequest struct {
	UserType         string `json:"userType"`
	ProviderType     string `json:"providerType"`
	Name             string `json:"name"`
	Remark           string `json:"remark"`
	ClientID         string `json:"clientId"`
	ClientSecret     string `json:"clientSecret"`
	AuthorizationURL string `json:"authorizationUrl"`
	TokenURL         string `json:"tokenUrl"`
	UserInfoURL      string `json:"userInfoUrl"`
	AgentID          string `json:"agentId"`
	CallbackURL      string `json:"callbackUrl"`
	Scopes           string `json:"scopes"`
	Enabled          bool   `json:"enabled"`
	Sort             int    `json:"sort"`
}

type saveStorageConfigRequest struct {
	Name              string `json:"name"`
	StorageType       string `json:"storageType"`
	Endpoint          string `json:"endpoint"`
	Bucket            string `json:"bucket"`
	Region            string `json:"region"`
	AccessKey         string `json:"accessKey"`
	SecretKey         string `json:"secretKey"`
	BasePath          string `json:"basePath"`
	PublicBaseURL     string `json:"publicBaseUrl"`
	UseHTTPS          bool   `json:"useHttps"`
	PrivateAccess     bool   `json:"privateAccess"`
	MaxFileSize       uint64 `json:"maxFileSize"`
	AllowedExtensions string `json:"allowedExtensions"`
	IsDefault         bool   `json:"isDefault"`
	PathStyle         bool   `json:"pathStyle"`
	Enabled           bool   `json:"enabled"`
}

type saveMailConfigRequest struct {
	Name        string `json:"name"`
	SmtpHost    string `json:"smtpHost"`
	SmtpPort    int    `json:"smtpPort"`
	Encryption  string `json:"encryption"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	SenderName  string `json:"senderName"`
	SenderEmail string `json:"senderEmail"`
	IsDefault   bool   `json:"isDefault"`
	Enabled     bool   `json:"enabled"`
}

type saveSmsConfigRequest struct {
	Name       string `json:"name"`
	Provider   string `json:"provider"`
	AccessKey  string `json:"accessKey"`
	SecretKey  string `json:"secretKey"`
	SignName   string `json:"signName"`
	TemplateID string `json:"templateId"`
	AppID      string `json:"appId"`
	Region     string `json:"region"`
	Endpoint   string `json:"endpoint"`
	IsDefault  bool   `json:"isDefault"`
	Enabled    bool   `json:"enabled"`
}

// decryptForEdit turns a stored ciphertext into the plaintext the edit form
// needs. An empty or undecryptable value degrades to an empty field: an empty
// string is now a real value that clears the secret on save.
func decryptForEdit(ctx *app.Context, value string) string {
	if value == "" {
		return ""
	}
	if plain, err := ctx.Secrets.Decrypt(value); err == nil {
		return plain
	}
	return ""
}

// pickBilingual selects a plugin-declared label in the reader's language,
// falling back to the source language when a translation is empty.
func pickBilingual(text store.BilingualText, lang string) string {
	if lang == "en" && text.EN != "" {
		return text.EN
	}
	if text.ZH != "" {
		return text.ZH
	}
	return text.EN
}

func localizeConfigItems(r *http.Request, items []store.ConfigItem) any {
	lang := pkgi18n.Lang(r)
	for i := range items {
		if text := pickBilingual(items[i].NameLabels, lang); text != "" {
			items[i].Name = text
		}
		if text := pickBilingual(items[i].RemarkLabels, lang); text != "" {
			items[i].Remark = text
		}
		items[i].GroupLabel = pickBilingual(items[i].GroupLabels, lang)
	}
	// Preset configs store label/remark as i18n message IDs.
	return localizeList(r, items, "name", "remark", "groupLabel")
}

func localizeTenantConfigItems(r *http.Request, items []store.TenantConfigItem) any {
	lang := pkgi18n.Lang(r)
	for i := range items {
		if text := pickBilingual(items[i].NameLabels, lang); text != "" {
			items[i].Name = text
		}
		if text := pickBilingual(items[i].RemarkLabels, lang); text != "" {
			items[i].Remark = text
		}
		items[i].GroupLabel = pickBilingual(items[i].GroupLabels, lang)
	}
	return localizeList(r, items, "name", "remark", "groupLabel")
}

func listConfigsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListConfigs(r.Context(), r.URL.Query().Get("group"))
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.config_list_failed")
			return
		}
		for i := range items {
			if items[i].IsSecret {
				items[i].Value = decryptForEdit(ctx, items[i].Value)
			}
		}
		ok(w, r, localizeConfigItems(r, items))
	}
}

// listPublicConfigsHandler serves /api/system/configs/public with the current
// tenant's gated overrides merged into the values, so the UI config store sees
// tenant-effective values without knowing about sys_tenant_config.
func listPublicConfigsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListEffectiveConfigs(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.config_list_failed")
			return
		}
		ok(w, r, localizeConfigItems(r, items))
	}
}

// defaultUploadLimitMb is the fallback shown to the client when no enabled
// default storage backend exists. It matches the seeded storage config and
// keeps the upload hint meaningful before an operator has configured storage.
const defaultUploadLimitMb = 100

// storageBytesToLimitMb rounds a configured byte ceiling the same way the
// storage settings page displays maxFileSize: whole MiB, never zero for a
// configured backend. A non-positive value means "no usable ceiling".
func storageBytesToLimitMb(bytes uint64) int {
	if bytes == 0 {
		return 0
	}
	return int((bytes + (1<<20 - 1)) / (1 << 20))
}

// uploadLimitHandler exposes the upload size ceiling from the very same
// default storage config the upload endpoint validates against. Login-only and
// deliberately free of a permission code: every signed-in user needs the
// number to render the dropzone hint, and it carries no secret. Returning the
// effective value (instead of duplicating a constant in the UI) keeps the
// hint and the server-side 413 verdict in lockstep when an operator changes
// sys_storage_config.max_file_size.
func uploadLimitHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limitMb := defaultUploadLimitMb
		if config, err := ctx.Auth.DefaultStorageConfig(r.Context()); err == nil {
			if mb := storageBytesToLimitMb(config.MaxFileSize); mb > 0 {
				limitMb = mb
			}
		}
		ok(w, r, map[string]int{"maxFileSizeMb": limitMb})
	}
}

// mailStatusHandler reports whether a usable default SMTP account exists.
// Login-only and permission-free like /system/configs/public and
// /system/upload-limit: every signed-in page that offers a mail-only action
// (email-change code, invite, template test) needs the flag to disable the
// control up front instead of letting the server refuse the click.
func mailStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ok(w, r, map[string]bool{"configured": ctx.MailConfigured(r.Context())})
	}
}

// smsStatusHandler reports whether a usable default SMS gateway exists.
// Login-only and permission-free like mail-status: the profile page needs the
// flag to disable self-service mobile editing up front instead of letting the
// server refuse the click after the user fills in the form.
func smsStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		configured := ctx.Sms != nil && ctx.Sms.Configured(r.Context())
		ok(w, r, map[string]bool{"configured": configured})
	}
}

func updateConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(pathvarValue(r, "key"))
		if key == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.config_key_required")
			return
		}
		var req updateConfigRequest
		if !decode(w, r, &req) {
			return
		}
		metadata, err := ctx.Auth.ConfigMetadata(r.Context(), key)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, 40401, "errors.config_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.config_read_failed")
			return
		}
		// Plugin-owned defaults belong to the plugin's Meta declaration;
		// sync re-applies them on startup, so editing here would be lost.
		if metadata.OwnerPlugin != "" {
			fail(w, r, http.StatusNotFound, 40401, "errors.config_not_found")
			return
		}
		if errKey := configValueErrorKey(metadata, key, req.Value); errKey != "" {
			fail(w, r, http.StatusBadRequest, 40001, errKey)
			return
		}
		value := req.Value
		if metadata.IsSecret {
			value, err = ctx.Secrets.Encrypt(value)
			if err != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.config_encrypt_failed")
				return
			}
		}
		operatorID, _ := currentUserID(r.Context())
		annotateAuditChange(r, "update", "config", key, metadata.Name,
			map[string]string{"key": key, "value": auditConfigValue(metadata.IsSecret, metadata.Value)},
			map[string]string{"key": key, "value": auditConfigValue(metadata.IsSecret, req.Value)},
		)
		if err := ctx.Auth.UpdateConfig(r.Context(), key, value, operatorID); err != nil {
			if strings.Contains(err.Error(), "readonly") {
				fail(w, r, http.StatusConflict, 40901, "errors.settings.readonly")
				return
			}
			fail(w, r, http.StatusInternalServerError, 50000, "errors.config_save_failed")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

// configValueErrorKey validates one submitted value against the catalogue
// metadata and the per-key bounds. "" means the value is acceptable. Shared by
// the platform update route and the tenant override routes.
func configValueErrorKey(metadata store.ConfigItem, key, value string) string {
	// Declarative plugin bounds/requiredness live in sys_config.plugin_meta.
	if metadata.Required && strings.TrimSpace(value) == "" {
		return "errors.validation"
	}
	if !validateConfigValue(metadata.ValueType, value) {
		return "errors.config_type_mismatch"
	}
	if metadata.ValueType == "number" && (metadata.Min != nil || metadata.Max != nil) {
		number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return "errors.config_type_mismatch"
		}
		if (metadata.Min != nil && number < *metadata.Min) || (metadata.Max != nil && number > *metadata.Max) {
			return "errors.validation"
		}
	}
	if key == "security.password.minLength" {
		length, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || length < 8 || length > 64 {
			return "errors.password_min_length_invalid"
		}
	}
	// security.captcha.type is a numeric enum: 0 = off, 1/2/3 = slide/click/rotate.
	if key == "security.captcha.type" {
		kind, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || kind < 0 || kind > 3 {
			return "errors.captcha_type_invalid"
		}
	}
	minValue, maxValue, bounded := 0, 0, false
	switch key {
	case "security.inviteTtlHours":
		minValue, maxValue, bounded = 1, 720, true
	case "notice.revokeWindowMinutes":
		// 0 = unlimited; upper bound is one year of minutes.
		minValue, maxValue, bounded = 0, 525600, true
	}
	if bounded {
		number, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || number < minValue || number > maxValue {
			return "errors.validation"
		}
	}
	return ""
}

// listTenantConfigsHandler returns the config keys the current tenant may
// override, each with platform value, the tenant's override and the effective
// value. Without a tenant context (platform identity) the list still renders
// with overridden=false so the page can show the platform defaults.
func listTenantConfigsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListTenantOverrides(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.config_list_failed")
			return
		}
		ok(w, r, localizeTenantConfigItems(r, items))
	}
}

func updateTenantConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(pathvarValue(r, "key"))
		if key == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.config_key_required")
			return
		}
		// The fill trigger refuses tenant 0; answer with a readable 400 instead.
		if tenantID, _ := ctxkey.TenantIDFrom(r.Context()); tenantID == 0 {
			fail(w, r, http.StatusBadRequest, 40001, "errors.validation")
			return
		}
		var req updateConfigRequest
		if !decode(w, r, &req) {
			return
		}
		metadata, err := ctx.Auth.ConfigMetadata(r.Context(), key)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, 40401, "errors.config_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.config_read_failed")
			return
		}
		if errKey := configValueErrorKey(metadata, key, req.Value); errKey != "" {
			fail(w, r, http.StatusBadRequest, 40001, errKey)
			return
		}
		operatorID, _ := currentUserID(r.Context())
		annotateAuditChange(r, "update", "config", key, metadata.Name,
			map[string]string{"key": key, "value": auditConfigValue(metadata.IsSecret, tenantConfigEffective(ctx, r, key, metadata.Value))},
			map[string]string{"key": key, "value": auditConfigValue(metadata.IsSecret, req.Value)},
		)
		if err := ctx.Auth.UpsertTenantOverride(r.Context(), key, req.Value, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func resetTenantConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(pathvarValue(r, "key"))
		if key == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.config_key_required")
			return
		}
		if tenantID, _ := ctxkey.TenantIDFrom(r.Context()); tenantID == 0 {
			fail(w, r, http.StatusBadRequest, 40001, "errors.validation")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if metadata, err := ctx.Auth.ConfigMetadata(r.Context(), key); err == nil {
			annotateAuditChange(r, "delete", "config", key, metadata.Name,
				map[string]string{"key": key, "value": auditConfigValue(metadata.IsSecret, tenantConfigEffective(ctx, r, key, metadata.Value))},
				nil,
			)
		}
		if err := ctx.Auth.ResetTenantOverride(r.Context(), key, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func tenantConfigEffective(ctx *app.Context, r *http.Request, key, fallback string) string {
	items, err := ctx.Auth.ListTenantOverrides(r.Context())
	if err != nil {
		return fallback
	}
	for _, item := range items {
		if item.Key == key {
			return item.EffectiveValue
		}
	}
	return fallback
}

func listAuthProvidersHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListAuthProviders(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_provider_list_failed")
			return
		}
		// The edit form echoes the client secret in plaintext (原文回显), so the
		// list decrypts the ciphertext before it leaves the server.
		for i := range items {
			items[i].ClientSecret = decryptForEdit(ctx, items[i].ClientSecret)
		}
		ok(w, r, items)
	}
}

func createAuthProviderHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveAuthProviderRequest
		if !decode(w, r, &req) || !validateAuthProvider(w, r, ctx, req) {
			return
		}
		secret, err := ctx.Secrets.Encrypt(req.ClientSecret)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_provider_encrypt_failed")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		input := authProviderInput(req, secret)
		applyProviderDefaults(&input)
		id, err := ctx.Auth.CreateAuthProvider(r.Context(), input, operatorID)
		if err != nil {
			if errors.Is(err, store.ErrAuthProviderDuplicateEnabled) {
				failHTTP(w, r, apierrors.MapSettings(err))
				return
			}
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_provider_save_failed")
			return
		}
		// The callback URL embeds the provider id, which only exists after the
		// insert. When the operator left it empty, derive it from the request
		// origin now and store it so the admin page can show it for copying.
		if input.CallbackURL == "" {
			derived := derivedCallbackURL(r, id, input.UserType)
			if derived == "" {
				fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_callback_url_required")
				return
			}
			if err := ctx.Auth.SetAuthProviderCallbackURL(r.Context(), id, derived, operatorID); err != nil {
				fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_provider_save_failed")
				return
			}
		}
		ok(w, r, map[string]uint64{"id": id})
	}
}

func updateAuthProviderHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_id_invalid")
			return
		}
		var req saveAuthProviderRequest
		if !decode(w, r, &req) || !validateAuthProvider(w, r, ctx, req) {
			return
		}
		encrypted, err := ctx.Secrets.Encrypt(req.ClientSecret)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_provider_encrypt_failed")
			return
		}
		secret := encrypted
		operatorID, _ := currentUserID(r.Context())
		// user_type defines which subject a provider serves; changing it in
		// place would silently re-target existing bindings.
		storedUserType, err := ctx.Auth.AuthProviderUserType(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, r, http.StatusNotFound, 40401, "errors.oauth_provider_unavailable")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oauth_provider_list_failed")
			return
		}
		if inputUserType(req.UserType) != storedUserType {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_user_type_immutable")
			return
		}
		input := authProviderInput(req, secret)
		applyProviderDefaults(&input)
		if input.CallbackURL == "" {
			derived := derivedCallbackURL(r, id, input.UserType)
			if derived == "" {
				fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_callback_url_required")
				return
			}
			input.CallbackURL = derived
		}
		if err := ctx.Auth.UpdateAuthProvider(r.Context(), id, input, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func deleteAuthProviderHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_id_invalid")
			return
		}
		if err := ctx.Auth.DeleteAuthProvider(r.Context(), id); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func updateAuthProviderStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_id_invalid")
			return
		}
		var req updateEnabledRequest
		if !decode(w, r, &req) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_status_invalid")
			return
		}
		if err := ctx.Auth.UpdateAuthProviderStatus(r.Context(), id, req.Enabled); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func listStorageConfigsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListStorageConfigs(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_config_load_failed")
			return
		}
		for i := range items {
			items[i].AccessKey = decryptForEdit(ctx, items[i].AccessKey)
			items[i].SecretKey = decryptForEdit(ctx, items[i].SecretKey)
		}
		ok(w, r, items)
	}
}

func createStorageConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveStorageConfigRequest
		if !decode(w, r, &req) || !validateStorageConfig(w, r, req) {
			return
		}
		accessKey, secretKey, err := encryptStorageSecrets(ctx, req.AccessKey, req.SecretKey)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_encrypt_failed")
			return
		}
		input := storageConfigInput(req, accessKey, secretKey)
		operatorID, _ := currentUserID(r.Context())
		id, err := ctx.Auth.CreateStorageConfig(r.Context(), input, operatorID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_config_save_failed")
			return
		}
		ok(w, r, map[string]uint64{"id": id})
	}
}

func updateStorageConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.storage_id_invalid")
			return
		}
		var req saveStorageConfigRequest
		if !decode(w, r, &req) || !validateStorageConfig(w, r, req) {
			return
		}
		accessKey, secretKey, err := encryptStorageSecrets(ctx, req.AccessKey, req.SecretKey)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.storage_encrypt_failed")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		input := storageConfigInput(req, accessKey, secretKey)
		if err := ctx.Auth.UpdateStorageConfig(r.Context(), id, input, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func updateStorageConfigStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.storage_id_invalid")
			return
		}
		var req updateEnabledRequest
		if !decode(w, r, &req) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.storage_status_invalid")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.UpdateStorageConfigStatus(r.Context(), id, req.Enabled, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func setDefaultStorageConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.storage_id_invalid")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.SetDefaultStorageConfig(r.Context(), id, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func deleteStorageConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.storage_id_invalid")
			return
		}
		if err := ctx.Auth.DeleteStorageConfig(r.Context(), id); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func listMailConfigsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListMailConfigs(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.mail_config_load_failed")
			return
		}
		// The edit form echoes the SMTP password in plaintext (原文回显), so the
		// list decrypts the ciphertext before it leaves the server.
		for i := range items {
			items[i].Password = decryptForEdit(ctx, items[i].Password)
		}
		ok(w, r, items)
	}
}

func createMailConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveMailConfigRequest
		if !decode(w, r, &req) || !validateMailConfig(w, r, req) {
			return
		}
		password, err := ctx.Secrets.Encrypt(req.Password)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.mail_config_encrypt_failed")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		id, err := ctx.Auth.CreateMailConfig(r.Context(), mailConfigInput(req, password), operatorID)
		if err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]uint64{"id": id})
	}
}

func updateMailConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_id_invalid")
			return
		}
		var req saveMailConfigRequest
		if !decode(w, r, &req) || !validateMailConfig(w, r, req) {
			return
		}
		// The list echoes the password in plaintext. An empty string is a real
		// value: it is encrypted and stored, which clears the SMTP password.
		password, err := ctx.Secrets.Encrypt(req.Password)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.mail_config_encrypt_failed")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.UpdateMailConfig(r.Context(), id, mailConfigInput(req, password), operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func updateMailConfigStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_id_invalid")
			return
		}
		var req updateEnabledRequest
		if !decode(w, r, &req) {
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.UpdateMailConfigStatus(r.Context(), id, req.Enabled, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func setDefaultMailConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_id_invalid")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.SetDefaultMailConfig(r.Context(), id, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

// unsetDefaultMailConfigHandler allows an explicit "no default" state. Mail
// actions then refuse to send until an account is promoted again.
func unsetDefaultMailConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_id_invalid")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.UnsetDefaultMailConfig(r.Context(), id, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func deleteMailConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_id_invalid")
			return
		}
		if err := ctx.Auth.DeleteMailConfig(r.Context(), id); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func listSmsConfigsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := ctx.Auth.ListSmsConfigs(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.sms_config_load_failed")
			return
		}
		// Echo keys in plaintext so the edit form shows the saved values,
		// mirroring the mail-config list behaviour.
		for i := range items {
			items[i].AccessKey = decryptForEdit(ctx, items[i].AccessKey)
			items[i].SecretKey = decryptForEdit(ctx, items[i].SecretKey)
		}
		ok(w, r, items)
	}
}

func createSmsConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req saveSmsConfigRequest
		if !decode(w, r, &req) || !validateSmsConfig(w, r, req) {
			return
		}
		accessKey, secretKey, err := encryptSmsSecrets(ctx, req.AccessKey, req.SecretKey)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.sms_config_encrypt_failed")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		id, err := ctx.Auth.CreateSmsConfig(r.Context(), smsConfigInput(req, accessKey, secretKey), operatorID)
		if err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]uint64{"id": id})
	}
}

func updateSmsConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_id_invalid")
			return
		}
		var req saveSmsConfigRequest
		if !decode(w, r, &req) || !validateSmsConfig(w, r, req) {
			return
		}
		// The template id moved to the SMS scene page (sys_sms_template);
		// the admin form no longer sends it. Treat an absent/empty value as
		// "keep the stored legacy fallback" instead of silently blanking it.
		if strings.TrimSpace(req.TemplateID) == "" {
			if existing, err := ctx.Auth.SmsConfigByID(r.Context(), id); err == nil {
				req.TemplateID = existing.TemplateID
			}
		}
		// The endpoint edit box is only shown for custom gateways now. For
		// aliyun / tencent an empty value means "unchanged": the form cannot
		// have cleared it, and the stored override (if any) stays effective.
		if req.Provider != "custom" && strings.TrimSpace(req.Endpoint) == "" {
			if existing, err := ctx.Auth.SmsConfigByID(r.Context(), id); err == nil {
				req.Endpoint = existing.Endpoint
			}
		}
		accessKey, secretKey, err := encryptSmsSecrets(ctx, req.AccessKey, req.SecretKey)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.sms_config_encrypt_failed")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.UpdateSmsConfig(r.Context(), id, smsConfigInput(req, accessKey, secretKey), operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func updateSmsConfigStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_id_invalid")
			return
		}
		var req updateEnabledRequest
		if !decode(w, r, &req) {
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.UpdateSmsConfigStatus(r.Context(), id, req.Enabled, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func setDefaultSmsConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_id_invalid")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.SetDefaultSmsConfig(r.Context(), id, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

// unsetDefaultSmsConfigHandler allows an explicit "no default" state; SMS-only
// features then stop sending until a gateway is promoted again.
func unsetDefaultSmsConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_id_invalid")
			return
		}
		operatorID, _ := currentUserID(r.Context())
		if err := ctx.Auth.UnsetDefaultSmsConfig(r.Context(), id, operatorID); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func deleteSmsConfigHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_id_invalid")
			return
		}
		if err := ctx.Auth.DeleteSmsConfig(r.Context(), id); err != nil {
			writeSettingsError(w, r, err)
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

// configIntEffectiveWithDefault reads a numeric config value inside [min, max]
// against the merged tenant-effective read path; missing, malformed or
// out-of-range values keep the caller's built-in default. A non-zero tenantID
// resolves for that explicit tenant (platform routes run with RLS bypass);
// 0 uses the request tenant.
func configIntEffectiveWithDefault(ctx context.Context, repo *store.AuthRepository, key string, tenantID uint64, fallback, min, max int) int {
	if repo == nil {
		return fallback
	}
	var (
		value string
		err   error
	)
	if tenantID == 0 {
		value, err = repo.EffectiveConfigValue(ctx, key)
	} else {
		value, err = repo.EffectiveConfigValueForTenant(ctx, key, tenantID)
	}
	if err != nil {
		return fallback
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || parsed < min || parsed > max {
		return fallback
	}
	return parsed
}

func validateConfigValue(valueType, value string) bool {
	switch valueType {
	case "string", "encrypted_string":
		return true
	case "number":
		_, err := strconv.ParseFloat(value, 64)
		return err == nil
	case "boolean":
		_, err := strconv.ParseBool(value)
		return err == nil
	case "json":
		return json.Valid([]byte(value))
	default:
		return false
	}
}

// authProviderTypes is the closed set of provider types the core adapters know
// how to drive. Anything else would silently fall through to the generic OAuth2
// branch, so unknown values are rejected instead of guessed.
var authProviderTypes = map[string]bool{
	"github": true, "google": true, "gitlab": true,
	"wechat": true, "dingtalk": true, "feishu": true, "wecom": true, "apple": true,
}

// memberProviderTypes are configured centrally for the member plugin. Core only
// validates the whitelist and stores the encrypted secret; the adapters and
// login endpoints live in plugins/member (P2).
var memberProviderTypes = map[string]bool{
	"wechat_mini": true, "wechat_mp": true, "douyin": true,
}

func inputUserType(raw string) string {
	if v := strings.TrimSpace(raw); v == "member" {
		return "member"
	}
	return "admin"
}

func validateAuthProvider(w http.ResponseWriter, r *http.Request, ctx *app.Context, req saveAuthProviderRequest) bool {
	userType := inputUserType(req.UserType)
	providerType := strings.TrimSpace(req.ProviderType)
	allowed := authProviderTypes
	if userType == "member" {
		allowed = memberProviderTypes
	}
	if !allowed[providerType] || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.ClientID) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_fields_invalid")
		return false
	}
	if strings.TrimSpace(req.ClientSecret) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_client_secret_required")
		return false
	}
	if providerType == "wecom" && strings.TrimSpace(req.AgentID) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_agent_id_required")
		return false
	}
	allowPrivate := ctx != nil && ctx.Config.AllowDevSecrets
	// Endpoints are optional (vendor defaults or blank) but any supplied value
	// must be a valid, public HTTPS URL (HTTP/localhost is dev-only).
	for _, endpoint := range []struct {
		labelKey string
		value    string
	}{
		{labelKey: "subjects.oauth_authorization_url", value: req.AuthorizationURL},
		{labelKey: "subjects.oauth_token_url", value: req.TokenURL},
		{labelKey: "subjects.oauth_userinfo_url", value: req.UserInfoURL},
		{labelKey: "subjects.oauth_callback_url", value: req.CallbackURL},
	} {
		if strings.TrimSpace(endpoint.value) == "" {
			continue
		}
		if !validOAuthURL(endpoint.value, allowPrivate) {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_endpoint_url_invalid", map[string]any{
				"Label": localized(r, endpoint.labelKey),
			})
			return false
		}
	}
	if providerType == "apple" && strings.TrimSpace(req.ClientSecret) != "" {
		if _, err := appleClientSecret(strings.TrimSpace(req.ClientID), req.ClientSecret); err != nil {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_apple_secret_invalid")
			return false
		}
	}
	return true
}

// validOAuthURL accepts absolute HTTP(S) URLs without credentials or fragment.
// Production (allowPrivate=false) requires HTTPS and rejects loopback/private
// literals; local development may use http://localhost / 127.0.0.1.
func validOAuthURL(value string, allowPrivate bool) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return false
	}
	switch parsed.Scheme {
	case "https":
	case "http":
		if !allowPrivate {
			return false
		}
	default:
		return false
	}
	if !allowPrivate && isPrivateHost(host) {
		return false
	}
	return true
}

func isPrivateHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return !isPublicIP(ip)
	}
	return false
}

// applyProviderDefaults fills blank endpoints/scopes from the vendor table so
// rows saved through the admin form always carry the endpoints the runtime
// uses.
func applyProviderDefaults(input *store.SaveAuthProviderInput) {
	defaults, ok := defaultEndpointsFor(input.ProviderType)
	if !ok {
		return
	}
	if input.AuthorizationURL == "" {
		input.AuthorizationURL = defaults.AuthorizeURL
	}
	if input.TokenURL == "" {
		input.TokenURL = defaults.TokenURL
	}
	if input.UserInfoURL == "" {
		input.UserInfoURL = defaults.UserInfoURL
	}
	if input.Scopes == "" {
		input.Scopes = defaults.Scopes
	}
}

// derivedCallbackURL builds the callback URL from the browser-facing origin
// and the provider id, mirroring the route the backend serves. Member providers
// belong to the member portal, not the admin login flow.
func derivedCallbackURL(r *http.Request, providerID uint64, userType string) string {
	origin := requestOrigin(r)
	if origin == "" {
		return ""
	}
	if userType == "member" {
		return fmt.Sprintf("%s/api/member-portal/oauth/%d/callback", origin, providerID)
	}
	return fmt.Sprintf("%s/api/auth/oauth/%d/callback", origin, providerID)
}

func authProviderInput(req saveAuthProviderRequest, encryptedSecret string) store.SaveAuthProviderInput {
	return store.SaveAuthProviderInput{
		UserType:     inputUserType(req.UserType),
		ProviderType: strings.TrimSpace(req.ProviderType), Name: strings.TrimSpace(req.Name),
		Remark:                strings.TrimSpace(req.Remark),
		ClientID:              strings.TrimSpace(req.ClientID),
		ClientSecretEncrypted: encryptedSecret, AuthorizationURL: strings.TrimSpace(req.AuthorizationURL),
		TokenURL: strings.TrimSpace(req.TokenURL), UserInfoURL: strings.TrimSpace(req.UserInfoURL),
		AgentID:     strings.TrimSpace(req.AgentID),
		CallbackURL: strings.TrimSpace(req.CallbackURL),
		Scopes:      strings.TrimSpace(req.Scopes), Enabled: req.Enabled, Sort: req.Sort,
	}
}

func validateMailConfig(w http.ResponseWriter, r *http.Request, req saveMailConfigRequest) bool {
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.SmtpHost) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_fields_invalid")
		return false
	}
	// SMTP 账号 is required; the password may be empty and is then cleared.
	if strings.TrimSpace(req.Username) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_username_required")
		return false
	}
	if req.SmtpPort < 1 || req.SmtpPort > 65535 {
		fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_port_invalid")
		return false
	}
	if req.Encryption != "tls" && req.Encryption != "starttls" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_encryption_invalid")
		return false
	}
	// 发件人 / 发件邮箱 are optional; the address must be well-formed when given.
	if senderEmail := strings.TrimSpace(req.SenderEmail); senderEmail != "" {
		if err := validation.ValidateEmail(senderEmail); err != nil {
			fail(w, r, http.StatusBadRequest, 40001, "errors.mail_config_sender_email_invalid")
			return false
		}
	}
	return true
}

func mailConfigInput(req saveMailConfigRequest, passwordEncrypted string) store.SaveMailConfigInput {
	return store.SaveMailConfigInput{
		Name: strings.TrimSpace(req.Name), SmtpHost: strings.TrimSpace(req.SmtpHost),
		SmtpPort: req.SmtpPort, Encryption: req.Encryption,
		Username: strings.TrimSpace(req.Username), PasswordEncrypted: passwordEncrypted,
		SenderName: strings.TrimSpace(req.SenderName), SenderEmail: strings.TrimSpace(req.SenderEmail),
		IsDefault: req.IsDefault, Enabled: req.Enabled,
	}
}

func validateSmsConfig(w http.ResponseWriter, r *http.Request, req saveSmsConfigRequest) bool {
	if strings.TrimSpace(req.Name) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_fields_invalid")
		return false
	}
	switch req.Provider {
	case "aliyun", "tencent", "custom":
	default:
		fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_provider_invalid")
		return false
	}
	if strings.TrimSpace(req.AccessKey) == "" || strings.TrimSpace(req.SecretKey) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_keys_required")
		return false
	}
	if strings.TrimSpace(req.SignName) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_signname_required")
		return false
	}
	// Tencent Cloud SMS rejects every send without SmsSdkAppId, so the field is
	// mandatory for that provider; aliyun / custom gateways may leave it empty.
	if req.Provider == "tencent" && strings.TrimSpace(req.AppID) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_appid_required")
		return false
	}
	// The endpoint is only editable for custom gateways: for aliyun / tencent
	// the UI no longer sends it (the vendor defaults apply). A custom gateway
	// has no vendor API to fall back on — the endpoint IS the integration, so
	// it must be present and must be an absolute http(s) URL; anything else
	// would only surface as a send-time failure.
	if req.Provider == "custom" {
		endpoint := strings.TrimSpace(req.Endpoint)
		if endpoint == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_endpoint_required")
			return false
		}
		parsed, err := url.Parse(endpoint)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			fail(w, r, http.StatusBadRequest, 40001, "errors.sms_config_endpoint_invalid")
			return false
		}
	}
	return true
}

func encryptSmsSecrets(ctx *app.Context, accessKey, secretKey string) (string, string, error) {
	encryptedAccessKey, err := ctx.Secrets.Encrypt(accessKey)
	if err != nil {
		return "", "", err
	}
	encryptedSecretKey, err := ctx.Secrets.Encrypt(secretKey)
	if err != nil {
		return "", "", err
	}
	return encryptedAccessKey, encryptedSecretKey, nil
}

func smsConfigInput(req saveSmsConfigRequest, accessKey, secretKey string) store.SaveSmsConfigInput {
	return store.SaveSmsConfigInput{
		Name: strings.TrimSpace(req.Name), Provider: req.Provider,
		AccessKeyEncrypted: accessKey, SecretKeyEncrypted: secretKey,
		SignName: strings.TrimSpace(req.SignName), TemplateID: strings.TrimSpace(req.TemplateID),
		AppID:  strings.TrimSpace(req.AppID),
		Region: strings.TrimSpace(req.Region), Endpoint: strings.TrimSpace(req.Endpoint),
		IsDefault: req.IsDefault, Enabled: req.Enabled,
	}
}

func validateStorageConfig(w http.ResponseWriter, r *http.Request, req saveStorageConfigRequest) bool {
	if strings.TrimSpace(req.Name) == "" || (req.StorageType != "local" && req.StorageType != "s3") {
		fail(w, r, http.StatusBadRequest, 40001, "errors.storage_fields_invalid")
		return false
	}
	if req.StorageType == "local" && strings.TrimSpace(req.BasePath) == "" {
		fail(w, r, http.StatusBadRequest, 40001, "errors.storage_local_path_required")
		return false
	}
	if req.StorageType == "s3" && (strings.TrimSpace(req.Endpoint) == "" || strings.TrimSpace(req.Bucket) == "") {
		fail(w, r, http.StatusBadRequest, 40001, "errors.storage_s3_endpoint_required")
		return false
	}
	if req.MaxFileSize == 0 {
		fail(w, r, http.StatusBadRequest, 40001, "errors.storage_max_size_invalid")
		return false
	}
	return true
}

func storageConfigInput(req saveStorageConfigRequest, accessKey, secretKey string) store.SaveStorageConfigInput {
	pathStyle := req.PathStyle && req.StorageType == "s3"
	return store.SaveStorageConfigInput{
		Name: strings.TrimSpace(req.Name), StorageType: req.StorageType, Endpoint: strings.TrimSpace(req.Endpoint),
		Bucket: strings.TrimSpace(req.Bucket), Region: strings.TrimSpace(req.Region),
		AccessKeyEncrypted: accessKey, SecretKeyEncrypted: secretKey, BasePath: strings.TrimSpace(req.BasePath),
		PublicBaseURL: strings.TrimSpace(req.PublicBaseURL), UseHTTPS: req.UseHTTPS,
		PrivateAccess: req.PrivateAccess, MaxFileSize: req.MaxFileSize,
		AllowedExtensions: strings.TrimSpace(req.AllowedExtensions), IsDefault: req.IsDefault,
		PathStyle: pathStyle, Enabled: req.Enabled,
	}
}

func encryptStorageSecrets(ctx *app.Context, accessKey, secretKey string) (string, string, error) {
	encryptedAccessKey, err := ctx.Secrets.Encrypt(accessKey)
	if err != nil {
		return "", "", err
	}
	encryptedSecretKey, err := ctx.Secrets.Encrypt(secretKey)
	return encryptedAccessKey, encryptedSecretKey, err
}

func writeSettingsError(w http.ResponseWriter, r *http.Request, err error) {
	failHTTP(w, r, apierrors.MapSettings(err))
}
