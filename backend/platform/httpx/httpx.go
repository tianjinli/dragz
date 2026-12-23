// Package httpx holds the HTTP envelope and request helpers shared by the core
// API and plugins.
//
// Plugins are not allowed to import internal/httpapi (see
// scripts/check-imports.sh and docs/PLUGIN_CN.md §3), so every handler that
// wants the same response shape, error codes and localization had to copy
// these helpers. They live here once instead: the core httpapi package
// delegates to this package so the two can never drift apart.
//
// Everything here depends only on internal/pkg (ctxkey, errors, i18n) and the
// go-zero transport, so the platform layer stays free of plugins and the
// kernel stays free of platform.
package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	pkgi18n "dragz-admin/backend/internal/pkg/i18n"
)

// Envelope is the JSON body every endpoint returns:
// {"code":0,"message":"...","data":...}. Data is omitted when nil.
type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Localized translates message through the request translator, falling back to
// the raw message when no translator is attached (unit tests, public routes
// before localization).
func Localized(r *http.Request, message string, templateData ...map[string]any) string {
	translator, _ := r.Context().Value(ctxkey.Translator).(*pkgi18n.Translator)
	if translator != nil {
		return translator.T(r, message, templateData...)
	}
	return message
}

// LocalizedStored renders a DB text column that holds a message ID or a
// pkgi18n.StoredMessage envelope (see i18n.StoredMessage).
func LocalizedStored(r *http.Request, raw string) string {
	translator, _ := r.Context().Value(ctxkey.Translator).(*pkgi18n.Translator)
	if translator != nil {
		return translator.LocalizeStored(r, raw)
	}
	return raw
}

// OK writes the success envelope.
func OK(w http.ResponseWriter, r *http.Request, data any) {
	httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, Envelope{
		Code:    apierrors.CodeOK,
		Message: Localized(r, "common.ok"),
		Data:    data,
	})
}

// Fail writes an error envelope with a translated message.
func Fail(w http.ResponseWriter, r *http.Request, status, code int, message string, templateData ...map[string]any) {
	httpx.WriteJsonCtx(r.Context(), w, status, Envelope{
		Code:    code,
		Message: Localized(r, message, templateData...),
	})
}

// FailData writes an error envelope that also carries a data payload.
func FailData(w http.ResponseWriter, r *http.Request, status, code int, message string, data any, templateData ...map[string]any) {
	httpx.WriteJsonCtx(r.Context(), w, status, Envelope{
		Code:    code,
		Message: Localized(r, message, templateData...),
		Data:    data,
	})
}

// FailHTTP writes an apierrors.HTTPError. When the payload carries a
// SubjectKey the translated subject is added as "Subject" so the client can
// render "<message>: <subject>" without knowing the i18n key.
func FailHTTP(w http.ResponseWriter, r *http.Request, mapped apierrors.HTTPError) {
	data := mapped.Data
	if data != nil {
		if subjectKey, ok := data["SubjectKey"].(string); ok && subjectKey != "" {
			cloned := make(map[string]any, len(data)+1)
			for k, v := range data {
				if k == "SubjectKey" {
					continue
				}
				cloned[k] = v
			}
			cloned["Subject"] = Localized(r, subjectKey)
			Fail(w, r, mapped.Status, mapped.Code, mapped.Message, cloned)
			return
		}
	}
	Fail(w, r, mapped.Status, mapped.Code, mapped.Message, data)
}

// Decode reads a JSON request body into value. It writes the 400 envelope and
// returns false when the body cannot be decoded, so callers can simply return.
func Decode(w http.ResponseWriter, r *http.Request, value any) bool {
	if r.Body != nil && strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(value); err != nil {
			Fail(w, r, http.StatusBadRequest, apierrors.CodeBadRequest, "errors.bad_request")
			return false
		}
		return true
	}
	if err := httpx.ParseJsonBody(r, value); err != nil {
		Fail(w, r, http.StatusBadRequest, apierrors.CodeBadRequest, "errors.bad_request")
		return false
	}
	return true
}

// CurrentUserID returns the authenticated account id from the request context.
// The value may arrive as float64/int64/uint64/string depending on the
// producer (JWT claims vs. direct test contexts), so all are accepted.
func CurrentUserID(ctx context.Context) (uint64, bool) {
	value := ctx.Value(ctxkey.UserID)
	switch typed := value.(type) {
	case float64:
		return uint64(typed), typed > 0
	case int64:
		return uint64(typed), typed > 0
	case uint64:
		return typed, typed > 0
	case string:
		parsed, err := strconv.ParseUint(typed, 10, 64)
		return parsed, err == nil && parsed > 0
	default:
		return 0, false
	}
}

// PathID parses the ":id" path variable of the current request.
func PathID(r *http.Request) (uint64, bool) {
	value := pathvar.Vars(r)["id"]
	parsed, err := strconv.ParseUint(value, 10, 64)
	return parsed, err == nil && parsed > 0
}

// QueryInt parses a positive integer query value, falling back when the value
// is absent or not a positive integer.
func QueryInt(value string, fallback int) int {
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 {
		return fallback
	}
	return parsed
}
