package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/auditlog"
	"dragz-admin/backend/internal/pkg/ctxkey"
	pkgi18n "dragz-admin/backend/internal/pkg/i18n"
	"dragz-admin/backend/internal/pkg/ipgeo"
	"dragz-admin/backend/internal/security"
	"dragz-admin/backend/internal/store"
)

func listSessionsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		keyword := query.Get("keyword")
		userID := queryUint64(query.Get("userId"))
		// Same scope rule as the dashboard: super admins see every tenant,
		// everyone else only tokens issued under their current tenant.
		var tenantScope *uint64
		if !platformCaller(r, ctx) {
			if tenantID, ok := ctxkey.TenantIDFrom(r.Context()); ok && tenantID != 0 {
				tenantScope = &tenantID
			}
		}
		var (
			items []store.Session
			total int64
			err   error
		)
		if userID > 0 {
			items, total, err = ctx.Auth.ListUserSessions(r.Context(), userID, tenantScope, keyword, page, pageSize)
		} else {
			var loginFrom, loginTo *time.Time
			if value := strings.TrimSpace(query.Get("loginFrom")); value != "" {
				parsed, parseErr := time.Parse(time.RFC3339, value)
				if parseErr != nil {
					fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
					return
				}
				loginFrom = &parsed
			}
			if value := strings.TrimSpace(query.Get("loginTo")); value != "" {
				parsed, parseErr := time.Parse(time.RFC3339, value)
				if parseErr != nil {
					fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
					return
				}
				loginTo = &parsed
			}
			location := strings.TrimSpace(query.Get("location"))
			var kinds []ipgeo.Kind
			if location != "" {
				labels := map[string]string{
					ipgeo.LabelPrivate:     localized(r, ipgeo.LabelPrivate),
					ipgeo.LabelLoopback:    localized(r, ipgeo.LabelLoopback),
					ipgeo.LabelLinkLocal:   localized(r, ipgeo.LabelLinkLocal),
					ipgeo.LabelUnspecified: localized(r, ipgeo.LabelUnspecified),
				}
				kinds = ipgeo.MatchKinds(location, labels)
			}
			items, total, err = ctx.Auth.ListSessions(r.Context(), store.OnlineUserFilter{
				TenantID:      tenantScope,
				Username:      query.Get("username"),
				Nickname:      query.Get("nickname"),
				IP:            query.Get("ip"),
				LocationKinds: kinds,
				LoginFrom:     loginFrom,
				LoginTo:       loginTo,
				Page:          page,
				PageSize:      pageSize,
			})
		}
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.session_list_failed")
			return
		}
		currentID, hasCurrent := currentRefreshSessionID(ctx, r)
		if hasCurrent && userID > 0 {
			found := false
			for i := range items {
				if items[i].ID == currentID {
					found = true
					break
				}
			}
			if !found {
				if current, err := ctx.Auth.SessionByID(r.Context(), currentID); err == nil && current.UserID == userID {
					items = append([]store.Session{current}, items...)
					total++
				}
			}
		}
		for i := range items {
			items[i].Location = localizedStored(r, items[i].Location)
			if hasCurrent && items[i].ID == currentID {
				items[i].IsCurrent = true
			}
		}
		payload := map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize}
		if hasCurrent {
			payload["currentSessionId"] = currentID
		}
		ok(w, r, payload)
	}
}

func revokeSessionHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.session_id_invalid")
			return
		}
		if currentID, ok := currentRefreshSessionID(ctx, r); ok && currentID == id {
			fail(w, r, http.StatusConflict, 40901, "errors.session_revoke_self")
			return
		}
		if err := ctx.Auth.RevokeSession(r.Context(), id, "administrator_revoked"); err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.session_not_found")
			return
		}
		ok(w, r, map[string]bool{"success": true})
	}
}

// revokeUserSessionsHandler force-logouts one account from the online-users
// page. It stays under system:session:manage so operations staff need not hold
// system:user:force-logout.
func revokeUserSessionsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := pathID(r)
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.user_id_invalid")
			return
		}
		if operatorID, ok := currentUserID(r.Context()); ok && operatorID == userID {
			fail(w, r, http.StatusConflict, 40901, "errors.session_force_logout_self")
			return
		}
		if err := ctx.Auth.ForceLogoutUser(r.Context(), userID); err != nil {
			fail(w, r, http.StatusNotFound, 40401, "errors.session_not_found")
			return
		}
		_ = ctx.WS.KickUserEverywhere(userID)
		ok(w, r, map[string]bool{"success": true})
	}
}

type revokeSessionsRequest struct {
	IDs []uint64 `json:"ids"`
}

func revokeSessionsBatchHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req revokeSessionsRequest
		if !decode(w, r, &req) {
			return
		}
		if len(req.IDs) == 0 {
			fail(w, r, http.StatusBadRequest, 40001, "errors.session_ids_invalid")
			return
		}
		if currentID, ok := currentRefreshSessionID(ctx, r); ok {
			for _, id := range req.IDs {
				if id == currentID {
					fail(w, r, http.StatusConflict, 40901, "errors.session_revoke_self")
					return
				}
			}
		}
		revoked, err := ctx.Auth.RevokeSessions(r.Context(), req.IDs, "administrator_revoked")
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.session_batch_revoke_failed")
			return
		}
		ok(w, r, map[string]any{"success": true, "revoked": revoked})
	}
}

// currentRefreshSession resolves the caller's live refresh-token row.
// Prefer the refresh cookie; otherwise fall back to the access JWT sid claim
// so 令牌列表 / switch-tenant can still find the active session.
func currentRefreshSession(ctx *app.Context, r *http.Request) (store.RefreshSession, bool) {
	if ctx == nil || ctx.Auth == nil {
		return store.RefreshSession{}, false
	}
	if cookie, err := r.Cookie(ctx.Config.RefreshCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
		session, err := ctx.Auth.FindRefreshSession(r.Context(), security.HashOpaqueToken(cookie.Value))
		if err == nil && !session.RevokedAt.Valid {
			return session, true
		}
	}
	if ctx.Tokens == nil {
		return store.RefreshSession{}, false
	}
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(header) < 8 || !strings.EqualFold(header[:7], "Bearer ") {
		return store.RefreshSession{}, false
	}
	claims, err := ctx.Tokens.ValidateAccess(strings.TrimSpace(header[7:]))
	if err != nil || claims.SessionID == 0 {
		return store.RefreshSession{}, false
	}
	session, err := ctx.Auth.FindRefreshSessionByID(r.Context(), claims.SessionID)
	if err != nil || session.RevokedAt.Valid {
		return store.RefreshSession{}, false
	}
	return session, true
}

// currentRefreshSessionID is the id form of currentRefreshSession for 令牌列表.
func currentRefreshSessionID(ctx *app.Context, r *http.Request) (uint64, bool) {
	session, ok := currentRefreshSession(ctx, r)
	if !ok {
		return 0, false
	}
	return session.ID, true
}

func listLoginLogsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		success, valid := optionalBool(query.Get("success"))
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.success_flag_invalid")
			return
		}
		var loginFrom, loginTo *time.Time
		if value := strings.TrimSpace(query.Get("loginFrom")); value != "" {
			parsed, parseErr := time.Parse(time.RFC3339, value)
			if parseErr != nil {
				fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
				return
			}
			loginFrom = &parsed
		}
		if value := strings.TrimSpace(query.Get("loginTo")); value != "" {
			parsed, parseErr := time.Parse(time.RFC3339, value)
			if parseErr != nil {
				fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
				return
			}
			loginTo = &parsed
		}
		items, total, err := ctx.Auth.ListLoginLogs(r.Context(), store.LoginLogFilter{
			Keyword:     query.Get("keyword"),
			Username:    query.Get("username"),
			IP:          query.Get("ip"),
			Success:     success,
			CreatedFrom: loginFrom,
			CreatedTo:   loginTo,
			Page:        page,
			PageSize:    pageSize,
		})
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.login_log_list_failed")
			return
		}
		// failure_reason holds a message ID; rows written before the switch hold
		// plain text, which localizedStored() returns unchanged.
		for i := range items {
			items[i].FailureReason = localizedStored(r, items[i].FailureReason)
			items[i].Location = localizedStored(r, items[i].Location)
		}
		ok(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}

// operationLabelLoader is the store surface needed to label audit rows.
// AuthRepository implements it; the interface keeps the mapping testable.
type operationLabelLoader interface {
	RouteLabels(ctx context.Context) ([]store.RouteLabel, error)
}

// localizeOperationLogRows resolves two kinds of display text for each audit
// row:
//
//   - OperationContent from the recorded permission's route label (source text),
//     kept for the detail drawer only;
//   - ModuleLabel / ActionLabel from the auditlog built-in catalogue, which are
//     the primary list labels.
//
// Historical rows are normalized at read time (coarse module, create_or_execute)
// without rewriting the audit table. Unknown codes render as the raw code.
func localizeOperationLogRows(r *http.Request, loader operationLabelLoader, items []store.OperationLog) []store.OperationLog {
	if len(items) == 0 {
		return items
	}
	sourceByCode := map[string]string{}
	if routes, err := loader.RouteLabels(r.Context()); err == nil {
		for _, route := range routes {
			if route.Code == "" {
				continue
			}
			if _, ok := sourceByCode[route.Code]; !ok {
				sourceByCode[route.Code] = route.Name
			}
		}
	}

	lang := pkgi18n.Lang(r)
	type normalizedCode struct{ module, action string }
	codes := make([]normalizedCode, len(items))
	for i := range items {
		module, action := auditlog.NormalizeStored(items[i].Module, items[i].Action, items[i].Permission)
		codes[i] = normalizedCode{string(module), string(action)}
	}

	for i := range items {
		code := strings.TrimSpace(items[i].Permission)
		items[i].OperationContent = sourceByCode[code]

		module, action := codes[i].module, codes[i].action
		items[i].ModuleLabel = auditlog.ModuleLabel(module, lang)
		items[i].ActionLabel = auditlog.ActionLabel(action, lang)
	}
	return items
}

// operationOption is one dropdown entry for the operation-log filters.
type operationOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// operationLogOptionsHandler serves the module/action filter catalog in the
// request language. Codes are stable; the labels come from the auditlog
// built-in catalogue.
func operationLogOptionsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ok(w, r, map[string]any{
			"modules": localizeOperationEntries(r, auditlog.Modules(), auditlog.ModuleLabel),
			"actions": localizeOperationEntries(r, auditlog.Actions(), auditlog.ActionLabel),
		})
	}
}

func localizeOperationEntries(r *http.Request, entries []auditlog.Entry,
	labelOf func(string, string) string) []operationOption {
	lang := pkgi18n.Lang(r)
	options := make([]operationOption, 0, len(entries))
	for _, entry := range entries {
		options = append(options, operationOption{Value: entry.Code, Label: labelOf(entry.Code, lang)})
	}
	return options
}

// permissionCodesMatchingOperation maps the 操作日志 操作内容 search text onto
// the permission codes a row could display for it: the request-language
// perm.<code> label, the button's stored source name, or the raw code itself.
// The candidate set is every perm.* locale key plus every RouteLabels code.
func permissionCodesMatchingOperation(r *http.Request, loader operationLabelLoader, text string) []string {
	translator, _ := r.Context().Value(ctxkey.Translator).(*pkgi18n.Translator)
	needle := strings.ToLower(strings.TrimSpace(text))
	if needle == "" {
		return nil
	}
	sourceByCode := map[string]string{}
	if routes, err := loader.RouteLabels(r.Context()); err == nil {
		for _, route := range routes {
			if route.Code == "" {
				continue
			}
			if _, ok := sourceByCode[route.Code]; !ok {
				sourceByCode[route.Code] = route.Name
			}
		}
	}
	codes := make(map[string]struct{}, len(sourceByCode))
	for code := range sourceByCode {
		codes[code] = struct{}{}
	}
	if translator != nil {
		for _, id := range translator.IDs("perm.") {
			code := strings.TrimPrefix(id, "perm.")
			if code != "" {
				codes[code] = struct{}{}
			}
		}
	}
	matches := make([]string, 0, len(codes))
	for code := range codes {
		if strings.Contains(strings.ToLower(code), needle) {
			matches = append(matches, code)
			continue
		}
		if source := sourceByCode[code]; source != "" && strings.Contains(strings.ToLower(source), needle) {
			matches = append(matches, code)
			continue
		}
		if translator != nil && translator.Has("perm."+code) {
			if strings.Contains(strings.ToLower(translator.T(r, "perm."+code)), needle) {
				matches = append(matches, code)
			}
		}
	}
	return matches
}

func listOperationLogsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		success, valid := optionalBool(query.Get("success"))
		if !valid {
			fail(w, r, http.StatusBadRequest, 40001, "errors.success_flag_invalid")
			return
		}
		var createdFrom, createdTo *time.Time
		if value := strings.TrimSpace(query.Get("createdFrom")); value != "" {
			parsed, parseErr := time.Parse(time.RFC3339, value)
			if parseErr != nil {
				fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
				return
			}
			createdFrom = &parsed
		}
		if value := strings.TrimSpace(query.Get("createdTo")); value != "" {
			parsed, parseErr := time.Parse(time.RFC3339, value)
			if parseErr != nil {
				fail(w, r, http.StatusBadRequest, 40001, "errors.bad_request")
				return
			}
			createdTo = &parsed
		}
		var permissions []string
		if operation := strings.TrimSpace(query.Get("operation")); operation != "" {
			permissions = permissionCodesMatchingOperation(r, ctx.Auth, operation)
			if len(permissions) == 0 {
				// Nothing the label search could match: return an empty page
				// instead of an unfiltered one.
				ok(w, r, map[string]any{"items": []store.OperationLog{}, "total": int64(0), "page": page, "pageSize": pageSize})
				return
			}
		}
		items, total, err := ctx.Auth.ListOperationLogs(r.Context(), store.OperationLogFilter{
			Keyword:     query.Get("keyword"),
			Module:      query.Get("module"),
			Action:      query.Get("action"),
			Username:    query.Get("username"),
			IP:          query.Get("ip"),
			Success:     success,
			Permissions: permissions,
			CreatedFrom: createdFrom,
			CreatedTo:   createdTo,
			Page:        page,
			PageSize:    pageSize,
		})
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.oper_log_list_failed")
			return
		}
		items = localizeOperationLogRows(r, ctx.Auth, items)
		for i := range items {
			items[i].Location = localizedStored(r, items[i].Location)
		}
		ok(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}

func optionalBool(value string) (*bool, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, true
	}
	parsed, err := strconv.ParseBool(value)
	return &parsed, err == nil
}
