package httpapi

import (
	"context"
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
		request := withAuditInput(r, input)
		recorder := &auditResponseWriter{ResponseWriter: w}
		// AUDIT-500R-001: the row is written through ctx.Defer, after the
		// tenant hook has committed or rolled back the business transaction —
		// otherwise a commit-stage failure would leave an audit row claiming
		// success for work that never landed. Defer also covers panic unwinds
		// (appContext.Close is deferred in main), which previously lost the
		// row entirely.
		outcome := ctxkey.TxOutcomeFrom(request.Context())
		ctx.Defer(func() {
			auditWrite(ctx, request, input, recorder, startedAt, outcome)
		})
		next(recorder, request)
	}
}

// auditWrite lands one audit row after the request chain has fully unwound.
// Success requires BOTH a non-error response and a committed business
// transaction; a rollback under a 2xx/4xx response is recorded as the
// anomaly it is instead of a phantom success.
func auditWrite(ctx *app.Context, r *http.Request, input *store.OperationLogInput, recorder *auditResponseWriter, startedAt time.Time, outcome *ctxkey.TxVerdict) {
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

type auditInputKey struct{}

// withAuditInput hands the handler a mutable audit row so it can label the
// operation without writing a second log record.
func withAuditInput(r *http.Request, input *store.OperationLogInput) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), auditInputKey{}, input))
}

func auditInputFrom(ctx context.Context) *store.OperationLogInput {
	if ctx == nil {
		return nil
	}
	input, _ := ctx.Value(auditInputKey{}).(*store.OperationLogInput)
	return input
}

// annotateAudit labels the current request's audit row. Routes without an
// audit middleware (GET/HEAD/OPTIONS or route.Audit=false) simply have no row
// to annotate.
func annotateAudit(r *http.Request, action, targetType, targetID string) {
	input := auditInputFrom(r.Context())
	if input == nil {
		return
	}
	input.Action = action
	input.TargetType = targetType
	input.TargetID = targetID
}

// annotateAuditChange labels an audited mutation and stores curated before/after
// business snapshots for later review. Raw HTTP request/response bodies are
// intentionally never persisted here: they carry secrets, bloat the table, and
// obscure the business fact the drawer should show.
func annotateAuditChange(r *http.Request, action, targetType, targetID, targetName string, before, after any) {
	input := auditInputFrom(r.Context())
	if input == nil {
		return
	}
	if action != "" {
		input.Action = action
	}
	input.TargetType = targetType
	input.TargetID = targetID
	input.TargetName = targetName
	if before != nil {
		if raw, err := json.Marshal(before); err == nil {
			input.BeforeJSON = raw
		}
	}
	if after != nil {
		if raw, err := json.Marshal(after); err == nil {
			input.AfterJSON = raw
		}
	}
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
