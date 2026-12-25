package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/internal/validation"
)

func requirePlatform(appCtx *app.Context, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !platformCaller(r, appCtx) {
			fail(w, r, http.StatusForbidden, apierrors.CodeForbidden, "errors.platform_forbidden")
			return
		}
		next(w, r.WithContext(ctxkey.WithRLSBypass(r.Context(), true)))
	}
}

func platformCaller(r *http.Request, appCtx *app.Context) bool {
	userID, ok := currentUserID(r.Context())
	if !ok || appCtx == nil || appCtx.Auth == nil {
		return false
	}
	user, err := appCtx.Auth.FindUserByID(r.Context(), userID)
	return err == nil && user.Enabled && user.IsSuperAdmin
}

type createPlatformTenantRequest struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Slug   string `json:"slug"`
	Remark string `json:"remark"`
	// PlanID is required: an operator that picks no plan would get whichever
	// plan happens to sort first, which is not a decision they made.
	PlanID uint64 `json:"planId"`
	// ExpiresAt is required: scheme 1 uses a concrete plan end instead of a
	// trial switch. RFC3339 / date-time from the console DatePicker.
	ExpiresAt time.Time `json:"expiresAt"`
	// Enabled defaults to true when omitted.
	Enabled *bool `json:"enabled"`
	// AdminEmail seeds the initial tenant-admin invite. It is required so the
	// invite is bound to one address and only its owner can accept it.
	AdminEmail string `json:"adminEmail"`
}

type updatePlatformTenantRequest struct {
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Remark    string    `json:"remark"`
	PlanID    uint64    `json:"planId"`
	ExpiresAt time.Time `json:"expiresAt"`
	Enabled   *bool     `json:"enabled"`
}

type platformEnabledRequest struct {
	Enabled bool `json:"enabled"`
}

type platformSubscriptionRequest struct {
	PlanID uint64 `json:"planId"`
	Status string `json:"status"`
}

type platformImpersonateRequest struct {
	Reason string `json:"reason"`
	Hours  int    `json:"hours"`
}

func listPlatformTenantsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		enabledFilter := parseEnabledFilter(query.Get("enabled"))
		items, err := ctx.Tenants.ListPlatformTenants(r.Context(), query.Get("keyword"), enabledFilter, page, pageSize)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, items)
	}
}

func createPlatformTenantHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req createPlatformTenantRequest
		if !decode(w, r, &req) {
			return
		}
		req.Code = strings.TrimSpace(req.Code)
		req.Name = strings.TrimSpace(req.Name)
		req.Remark = strings.TrimSpace(req.Remark)
		if !validTenantCode(req.Code) || req.Name == "" || utf8.RuneCountInString(req.Name) > 128 ||
			utf8.RuneCountInString(req.Remark) > 500 || req.PlanID == 0 || req.ExpiresAt.IsZero() {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		slug := strings.ToLower(strings.TrimSpace(req.Slug))
		// No domain entered means no slug: do not derive one from the code,
		// otherwise a tenant the operator left without a domain gets one.
		if slug != "" {
			if message := slugErrorKey(slug); message != "" {
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, message)
				return
			}
		}
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		req.AdminEmail = strings.TrimSpace(req.AdminEmail)
		if req.AdminEmail == "" {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.email_required")
			return
		}
		if err := validation.ValidateEmail(req.AdminEmail); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.email_invalid")
			return
		}
		// Creating a tenant always mints an admin invite email; refuse when no
		// usable default SMTP account exists so the invite is not silently
		// skipped after the tenant and invite rows are written.
		if !ctx.MailConfigured(r.Context()) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.mail_not_configured")
			return
		}
		invitedBy, _ := currentUserID(r.Context())
		result, err := ctx.Tenants.CreatePlatformTenant(r.Context(), store.CreatePlatformTenantInput{
			Code: req.Code, Name: req.Name, Slug: slug, Remark: req.Remark,
			PlanID: req.PlanID, ExpiresAt: req.ExpiresAt, Enabled: enabled,
			AdminEmail: req.AdminEmail, InvitedBy: invitedBy,
		})
		switch {
		case errors.Is(err, store.ErrAlreadyMember):
			fail(w, r, http.StatusConflict, apierrors.CodeConflict, "errors.already_member")
			return
		case errors.Is(err, store.ErrInviteEmailRequired):
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.email_required")
			return
		case errors.Is(err, store.ErrNotFound):
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.plan_not_found")
			return
		}
		if writeTenantMutationError(w, r, err) {
			return
		}
		if result.InviteToken != "" {
			invite := store.Invite{
				TenantID: result.Tenant.ID, TenantName: result.Tenant.Name,
				Email: req.AdminEmail,
			}
			// Reload invite id for delivery bookkeeping when possible.
			if full, err := ctx.Tenants.InviteByToken(r.Context(), result.InviteToken); err == nil {
				invite = full
			}
			// The operator asked for a delivery report, so wait for SMTP here
			// instead of leaving the invite in "pending" after the response.
			result.InviteDelivery = deliverInvite(ctx, r, invite, result.InviteToken, invitedBy, true)
		}
		ok(w, r, result)
	}
}

func updatePlatformTenantHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.tenant_invalid")
			return
		}
		var req updatePlatformTenantRequest
		if !decode(w, r, &req) {
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.Remark = strings.TrimSpace(req.Remark)
		if req.Name == "" || utf8.RuneCountInString(req.Name) > 128 || utf8.RuneCountInString(req.Remark) > 500 ||
			req.PlanID == 0 || req.ExpiresAt.IsZero() {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		slug := strings.ToLower(strings.TrimSpace(req.Slug))
		if slug != "" {
			if message := slugErrorKey(slug); message != "" {
				fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, message)
				return
			}
		}
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		item, err := ctx.Tenants.UpdatePlatformTenant(r.Context(), id, store.UpdatePlatformTenantInput{
			Name: req.Name, Slug: slug, Remark: req.Remark,
			PlanID: req.PlanID, ExpiresAt: req.ExpiresAt, Enabled: enabled,
		})
		if errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.tenant_not_found")
			return
		}
		if errors.Is(err, store.ErrDuplicateEntry) {
			fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.slug_taken")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if req.Enabled != nil && !*req.Enabled {
			_ = ctx.WS.KickTenant(id)
		}
		ok(w, r, item)
	}
}

func updatePlatformTenantStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.tenant_invalid")
			return
		}
		var req platformEnabledRequest
		if !decode(w, r, &req) {
			return
		}
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if err := ctx.Tenants.UpdatePlatformTenantStatus(r.Context(), id, req.Enabled); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.tenant_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if !req.Enabled {
			_ = ctx.WS.KickTenant(id)
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func listPlatformPlansHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		items, err := ctx.Tenants.ListPlatformPlans(r.Context(), r.URL.Query().Get("keyword"))
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, items)
	}
}

func listPlatformPlanVersionsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, validID := pathID(r)
		if !validID {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		items, err := ctx.Tenants.ListPlanVersions(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.plan_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, items)
	}
}

func updatePlatformSubscriptionHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.tenant_invalid")
			return
		}
		var req platformSubscriptionRequest
		if !decode(w, r, &req) {
			return
		}
		req.Status = strings.TrimSpace(req.Status)
		if req.Status == "" {
			req.Status = "active"
		}
		if req.PlanID == 0 || utf8.RuneCountInString(req.Status) > 32 {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		subscriptionID, err := ctx.Tenants.ReplaceTenantSubscription(r.Context(), id, req.PlanID, req.Status)
		if errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.plan_not_found")
			return
		}
		if errors.Is(err, store.ErrInvalidSubscriptionTransition) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.subscription_transition")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		// The move may have trimmed the tenant's grants to the new plan bound.
		// The enforcer is in memory, so rebuild it before answering.
		if err := ctx.AfterRoleGrantsChanged(r.Context()); err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, map[string]any{"id": subscriptionID, "tenantId": id, "planId": req.PlanID, "status": req.Status})
	}
}

func impersonatePlatformTenantHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.tenant_invalid")
			return
		}
		var req platformImpersonateRequest
		if !decode(w, r, &req) {
			return
		}
		req.Reason = strings.TrimSpace(req.Reason)
		if req.Reason == "" || utf8.RuneCountInString(req.Reason) > 500 || req.Hours < 1 || req.Hours > 24 {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		userID, okUser := currentUserID(r.Context())
		if !okUser || ctx.Tenants == nil || ctx.Tokens == nil || ctx.Auth == nil {
			fail(w, r, http.StatusUnauthorized, apierrors.CodeUnauthorized, "errors.invalid_session")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), userID)
		if err != nil || !user.Enabled {
			fail(w, r, http.StatusUnauthorized, apierrors.CodeUnauthorized, "errors.account_unavailable")
			return
		}
		expiresAt := time.Now().Add(time.Duration(req.Hours) * time.Hour)
		impersonationID, err := ctx.Tenants.InsertImpersonation(r.Context(), id, userID, req.Reason, expiresAt)
		if errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.tenant_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		// AUDIT-TENANT-004: the token carries the imp claim so every request
		// re-checks the grant — revoking the row ends the token's reach.
		accessToken, accessExpires, err := ctx.Tokens.IssueImpersonatedAccess(user.ID, user.Username, user.TokenVersion, id, time.Duration(req.Hours)*time.Hour, impersonationID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.token_issue_failed")
			return
		}
		ok(w, r, map[string]any{
			"accessToken":     accessToken,
			"tokenType":       "Bearer",
			"expiresIn":       int64(time.Until(accessExpires).Seconds()),
			"impersonationId": impersonationID,
			"tenantId":        id,
		})
	}
}

// revokeImpersonationHandler ends an open impersonation grant (AUDIT-TENANT-004).
// Tokens minted against the row carry its id in the imp claim, so the tenant
// resolve refuses them on the next request — revocation is effective at once,
// not when the token expires.
func revokeImpersonationHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		impID, valid := pathID(r)
		if !valid || impID == 0 {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		if err := ctx.Tenants.RevokeImpersonation(r.Context(), impID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.impersonation_not_found")
				return
			}
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, map[string]any{"id": impID, "revoked": true})
	}
}

func validTenantCode(code string) bool {
	if code == "" || len(code) > 64 {
		return false
	}
	for _, r := range code {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

type planEntitlementBody struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type planWriteBody struct {
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Remark  *string `json:"remark"`
	Enabled *bool   `json:"enabled"`
	Sort    *int    `json:"sort"`
	// Seats and StorageBytes are the two limits the form edits directly. A nil
	// pointer leaves the stored entitlement alone; 0 means "not limited".
	Seats        *uint64 `json:"seats"`
	StorageBytes *uint64 `json:"storageBytes"`
	// Menus is the plan's menu binding: any live menu row, buttons included.
	Menus *[]uint64 `json:"menus"`
	// Quotas is the advanced area: extra quota.* keys.
	Quotas *[]planEntitlementBody `json:"quotas"`
}

func createPlatformPlanHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body planWriteBody
		if !decode(w, r, &body) {
			return
		}
		write, valid := normalizePlanWrite(body, true)
		if !valid {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		item, err := ctx.Tenants.CreatePlatformPlan(r.Context(), write)
		if errors.Is(err, store.ErrDuplicateEntry) {
			fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.plan_code_taken")
			return
		}
		if errors.Is(err, store.ErrPlanMenuPlatform) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.plan_menu_platform")
			return
		}
		if errors.Is(err, store.ErrPlanMenuInvalid) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.plan_menu_invalid")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, item)
	}
}

// planUpdateResult keeps the flat platform plan response and adds whether the
// save actually changed anything, so the console can distinguish a no-op save.
type planUpdateResult struct {
	store.PlatformPlan
	Changed bool `json:"changed"`
}

func updatePlatformPlanHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, validID := pathID(r)
		if !validID {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		var body planWriteBody
		if !decode(w, r, &body) {
			return
		}
		write, valid := normalizePlanWrite(body, false)
		if !valid {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		item, changed, err := ctx.Tenants.UpdatePlatformPlan(r.Context(), id, write)
		if errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.plan_not_found")
			return
		}
		if errors.Is(err, store.ErrDuplicateEntry) {
			fail(w, r, http.StatusConflict, apierrors.CodeDuplicate, "errors.plan_code_taken")
			return
		}
		if errors.Is(err, store.ErrPlanMenuPlatform) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.plan_menu_platform")
			return
		}
		if errors.Is(err, store.ErrPlanMenuInvalid) {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.plan_menu_invalid")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		// An edit may have trimmed every role on this plan to the new bound
		// (propagatePlan). The enforcer and the per-user role cache live in
		// memory, so rebuild them before answering — otherwise the API keeps
		// allowing what the plan just removed.
		if err := ctx.AfterRoleGrantsChanged(r.Context()); err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, planUpdateResult{PlatformPlan: item, Changed: changed})
	}
}

func updatePlatformPlanStatusHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, validID := pathID(r)
		if !validID {
			fail(w, r, http.StatusBadRequest, apierrors.CodeValidation, "errors.validation")
			return
		}
		var req platformEnabledRequest
		if !decode(w, r, &req) {
			return
		}
		if ctx.Tenants == nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		err := ctx.Tenants.UpdatePlatformPlanStatus(r.Context(), id, req.Enabled)
		if errors.Is(err, store.ErrNotFound) {
			fail(w, r, http.StatusNotFound, apierrors.CodeNotFound, "errors.plan_not_found")
			return
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.internal")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

func normalizePlanWrite(body planWriteBody, creating bool) (store.PlanWrite, bool) {
	body.Code = strings.TrimSpace(body.Code)
	body.Name = strings.TrimSpace(body.Name)
	if !validTenantCode(body.Code) || body.Name == "" || utf8.RuneCountInString(body.Name) > 128 {
		return store.PlanWrite{}, false
	}
	var remark *string
	if creating || body.Remark != nil {
		value := ""
		if body.Remark != nil {
			value = strings.TrimSpace(*body.Remark)
		}
		if utf8.RuneCountInString(value) > 500 {
			return store.PlanWrite{}, false
		}
		remark = &value
	}
	enabled := body.Enabled
	if creating && enabled == nil {
		value := true
		enabled = &value
	}
	if body.Sort != nil && (*body.Sort < -1_000_000 || *body.Sort > 1_000_000) {
		return store.PlanWrite{}, false
	}
	sort := body.Sort
	if creating && sort == nil {
		zero := 0
		sort = &zero
	}
	replace := creating || body.Seats != nil || body.StorageBytes != nil || body.Quotas != nil
	var entitlements []store.PlanEntitlement
	if replace {
		items := []store.PlanEntitlement{}
		if body.Seats != nil {
			items = append(items, store.PlanEntitlement{
				Key: "quota.seats", Value: strconv.FormatUint(*body.Seats, 10),
			})
		}
		if body.StorageBytes != nil {
			items = append(items, store.PlanEntitlement{
				Key: "quota.storage_bytes", Value: strconv.FormatUint(*body.StorageBytes, 10),
			})
		}
		if body.Quotas != nil {
			extra, ok := normalizeQuotas(*body.Quotas)
			if !ok {
				return store.PlanWrite{}, false
			}
			items = append(items, extra...)
		}
		entitlements = items
	}
	var menus *[]uint64
	if body.Menus != nil {
		ids, ok := normalizePlanMenus(*body.Menus)
		if !ok {
			return store.PlanWrite{}, false
		}
		menus = &ids
	}
	return store.PlanWrite{
		Code:                body.Code,
		Name:                body.Name,
		Remark:              remark,
		Enabled:             enabled,
		Sort:                sort,
		Entitlements:        entitlements,
		ReplaceEntitlements: replace,
		Menus:               menus,
	}, true
}

// normalizePlanMenus dedupes the submitted menu ids and caps the list. Whether
// each id is a live menu is decided in the store, where the same transaction
// writes the binding.
func normalizePlanMenus(ids []uint64) ([]uint64, bool) {
	if len(ids) > 500 {
		return nil, false
	}
	seen := make(map[uint64]struct{}, len(ids))
	out := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			return nil, false
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, true
}

// normalizeQuotas validates the advanced area. Keys are quota.* because that is
// what becomes a sys_tenant_quota row; seats and storage_bytes have their own
// fields and are refused here so one value cannot be set twice.
func normalizeQuotas(items []planEntitlementBody) ([]store.PlanEntitlement, bool) {
	if len(items) > 100 {
		return nil, false
	}
	out := make([]store.PlanEntitlement, 0, len(items))
	index := map[string]int{}
	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		value := strings.TrimSpace(item.Value)
		if !validEntitlementKey(key) || !strings.HasPrefix(key, "quota.") ||
			key == "quota.seats" || key == "quota.storage_bytes" {
			return nil, false
		}
		if _, err := strconv.ParseUint(value, 10, 64); err != nil {
			return nil, false
		}
		if at, ok := index[key]; ok {
			out[at].Value = value
			continue
		}
		index[key] = len(out)
		out = append(out, store.PlanEntitlement{Key: key, Value: value})
	}
	return out, true
}

func validEntitlementKey(key string) bool {
	if key == "" || len(key) > 128 {
		return false
	}
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}
