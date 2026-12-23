package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/auditlog"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/internal/store"
)

type auditResponseWriter struct {
	http.ResponseWriter
	status int
	body   []byte
}

func (w *auditResponseWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *auditResponseWriter) Write(value []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if len(w.body) < 64*1024 {
		remaining := 64*1024 - len(w.body)
		if remaining > len(value) {
			remaining = len(value)
		}
		w.body = append(w.body, value[:remaining]...)
	}
	return w.ResponseWriter.Write(value)
}

func auditRoute(ctx *app.Context, route plugin.Route, next http.HandlerFunc) http.HandlerFunc {
	if route.Audit != nil && !*route.Audit {
		return next
	}
	if route.Method == http.MethodGet || route.Method == http.MethodHead || route.Method == http.MethodOptions {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		startedAt := time.Now()
		requestID := sanitizeRequestID(r.Header.Get("X-Request-ID"))
		if requestID == "" {
			requestID = uuid.NewString()
		}
		w.Header().Set("X-Request-ID", requestID)
		userID, _ := currentUserID(r.Context())
		username, _ := r.Context().Value(ctxkey.Username).(string)
		permission := auditPermissionSource(route)
		module := auditlog.ModuleFromRoute(permission, route.AuditModule, route.Path)
		action := auditlog.ActionFromRoute(permission, route.AuditAction, route.Method)
		if !auditlog.ValidModule(string(module)) || !auditlog.ValidAction(string(action)) {
			logUnclassifiedAudit(route.Path, route.Method, permission, string(module), string(action), "route")
			next(w, r)
			return
		}
		targetType := auditTargetType(route.Path)
		input := &store.OperationLogInput{
			UserID: userID, Username: username, Module: string(module), Action: string(action),
			Permission: auditAttribution(route), Method: route.Method, Path: r.URL.Path,
			TargetType: targetType, TargetID: pathvarValue(r, "id"), RequestID: requestID,
			IP: clientIP(r), UserAgent: r.UserAgent(),
		}
		// The handler may refine Action/TargetType/TargetID (for example a
		// self-service password change versus an admin reset). It runs with
		// the annotated request, then the middleware writes this same input.
		request := auditlog.WithInput(r, input)
		recorder := &auditResponseWriter{ResponseWriter: w}
		// AUDIT-500R-001: write the row when this request's handler chain has
		// unwound (not at process shutdown via ctx.Defer), after the tenant
		// hook has committed or rolled back the business transaction —
		// otherwise a commit-stage failure would leave an audit row claiming
		// success for work that never landed. A Go defer also covers panic
		// unwinds, which previously lost the row entirely.
		outcome := ctxkey.TxOutcomeFrom(request.Context())
		write := func() {
			auditWrite(ctx, request, input, recorder, startedAt, outcome)
		}
		if finalizer := ctxkey.AuditFinalizerFrom(request.Context()); finalizer != nil {
			// The tenant hook owns the transaction: let it run the write once
			// the commit/rollback verdict is known.
			finalizer.Set(write)
		} else {
			// No tenant hook (standalone middleware in tests): write as the
			// handler chain unwinds instead of waiting for process shutdown.
			defer write()
		}
		next(recorder, request)
	}
}

// auditWrite lands one audit row after the request chain has fully unwound.
// Success requires BOTH a non-error response and a committed business
// transaction; a rollback under a 2xx/4xx response is recorded as the
// anomaly it is instead of a phantom success.
func auditWrite(ctx *app.Context, r *http.Request, input *store.OperationLogInput, recorder *auditResponseWriter, startedAt time.Time, outcome *ctxkey.TxVerdict) {
	// Handlers may refine the action via annotateAudit/annotateAuditChange.
	// Re-check the final codes so an out-of-catalogue annotation cannot land
	// as an unclassifiable row either.
	if !auditlog.ValidModule(input.Module) || !auditlog.ValidAction(input.Action) {
		logUnclassifiedAudit(input.Path, input.Method, input.Permission, input.Module, input.Action, "annotation")
		return
	}
	status := recorder.status
	if status == 0 {
		// No response was written (panic unwind): the business transaction
		// rolled back, so record a server error rather than a phantom 200.
		status = http.StatusInternalServerError
	}
	errorCode, errorMessage := auditError(recorder.body)
	committed := outcome == nil || outcome.Committed
	input.Success = status < http.StatusBadRequest && committed
	input.StatusCode = status
	input.DurationMS = time.Since(startedAt).Milliseconds()
	input.ErrorCode = errorCode
	input.ErrorMessage = errorMessage
	if !committed && errorCode == "" {
		input.ErrorCode = "tx_rolled_back"
	}
	// The audit row is written on its own short transaction, not the
	// request transaction: a rolled-back business request (5xx) must not
	// erase the record of the attempt — failed operations are exactly
	// what an audit trail exists for.
	if err := ctx.Auth.InsertOperationLogStandalone(r.Context(), *input); err != nil {
		logx.Errorw("insert operation log failed",
			logx.Field("requestId", input.RequestID),
			logx.Field("path", input.Path),
			logx.Field("error", err.Error()),
		)
	}
}

// logUnclassifiedAudit reports a mutating request whose module/action code is
// not in the auditlog catalogue. Such rows are skipped instead of being stored
// under a bogus generic module; kernel.Build validates declared routes at
// startup, so this is the last line of defense for dynamic annotations.
func logUnclassifiedAudit(path, method, permission, module, action, stage string) {
	logx.Errorw("skip unclassified operation log",
		logx.Field("stage", stage),
		logx.Field("method", method),
		logx.Field("path", path),
		logx.Field("permission", permission),
		logx.Field("module", module),
		logx.Field("action", action),
	)
}

// sanitizeRequestID keeps a client-supplied X-Request-ID inside the
// request_id VARCHAR(64) column and printable ASCII: an overlong or
// binary-laced header would otherwise fail the audit INSERT and lose the row.
func sanitizeRequestID(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 64 {
		value = value[:64]
	}
	clean := make([]byte, 0, len(value))
	for i := 0; i < len(value); i++ {
		if value[i] >= 0x20 && value[i] < 0x7f {
			clean = append(clean, value[i])
		}
	}
	return string(clean)
}

// annotateAudit labels the current request's audit row. Routes without an
// audit middleware (GET/HEAD/OPTIONS or route.Audit=false) simply have no row
// to annotate. The context plumbing lives in auditlog so plugin handlers can
// annotate their own rows too.
func annotateAudit(r *http.Request, action, targetType, targetID string) {
	auditlog.Annotate(r, action, targetType, targetID)
}

// annotateAuditChange labels an audited mutation and stores curated before/after
// business snapshots for later review. Raw HTTP request/response bodies are
// intentionally never persisted here: they carry secrets, bloat the table, and
// obscure the business fact the drawer should show.
func annotateAuditChange(r *http.Request, action, targetType, targetID, targetName string, before, after any) {
	auditlog.AnnotateChange(r, action, targetType, targetID, targetName, before, after)
}

// auditRedacted marks a secret config value in an audit snapshot.
const auditRedacted = "********"

func auditConfigValue(isSecret bool, value string) string {
	if isSecret {
		return auditRedacted
	}
	return value
}

func auditValueEqual(left, right any) bool {
	a, errA := json.Marshal(left)
	b, errB := json.Marshal(right)
	if errA != nil || errB != nil {
		return false
	}
	return string(a) == string(b)
}

// auditAttribution resolves the permission code recorded in audit rows:
// explicit AuditPermission first, then Permission, then AnyOf[0].
func auditAttribution(route plugin.Route) string {
	if route.AuditPermission != "" {
		return route.AuditPermission
	}
	if route.Permission != "" {
		return route.Permission
	}
	if len(route.AnyOf) > 0 {
		return route.AnyOf[0]
	}
	return ""
}

// auditPermissionSource is the permission code used to derive module/action.
// The recorded permission may be overridden by AuditPermission (for example
// platform routes record "platform"), but the derivation must use the real
// button code so module/action stay specific.
func auditPermissionSource(route plugin.Route) string {
	if route.Permission != "" {
		return route.Permission
	}
	if len(route.AnyOf) > 0 {
		return route.AnyOf[0]
	}
	return ""
}

// auditTargetType keeps the historical coarse target type (the first path
// segment after /api/<domain>/). Handlers refine it with annotateAuditChange.
func auditTargetType(routePath string) string {
	parts := strings.Split(strings.Trim(routePath, "/"), "/")
	if len(parts) >= 3 {
		return parts[2]
	}
	return ""
}

func auditError(body []byte) (string, string) {
	var payload struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", ""
	}
	if payload.Code == 0 {
		return "", ""
	}
	return strconv.Itoa(payload.Code), payload.Message
}
