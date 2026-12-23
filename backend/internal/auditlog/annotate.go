package auditlog

import (
	"context"
	"encoding/json"
	"net/http"

	"dragz-admin/backend/internal/store"
)

// inputKey carries the audit row the middleware will write for the current
// request. It lives here (not in internal/httpapi) so plugin handlers can
// annotate their audit rows without importing the core HTTP package.
type inputKey struct{}

// WithInput attaches the mutable audit row to the request context.
func WithInput(r *http.Request, input *store.OperationLogInput) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), inputKey{}, input))
}

// InputFrom returns the request's audit row, or nil when the route is not
// audited (GET/HEAD/OPTIONS or Audit=false).
func InputFrom(ctx context.Context) *store.OperationLogInput {
	if ctx == nil {
		return nil
	}
	input, _ := ctx.Value(inputKey{}).(*store.OperationLogInput)
	return input
}

// Annotate labels the current request's audit row.
func Annotate(r *http.Request, action, targetType, targetID string) {
	input := InputFrom(r.Context())
	if input == nil {
		return
	}
	input.Action = action
	input.TargetType = targetType
	input.TargetID = targetID
}

// AnnotateChange labels an audited mutation and stores curated before/after
// business snapshots for later review. Raw HTTP request/response bodies are
// intentionally never persisted here: they carry secrets, bloat the table, and
// obscure the business fact the drawer should show.
func AnnotateChange(r *http.Request, action, targetType, targetID, targetName string, before, after any) {
	input := InputFrom(r.Context())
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
