package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
)

type envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func pathvarValue(r *http.Request, key string) string {
	return pathvar.Vars(r)[key]
}

func ok(w http.ResponseWriter, r *http.Request, data any) {
	httpx.WriteJsonCtx(r.Context(), w, http.StatusOK, envelope{Code: apierrors.CodeOK, Message: localized(r, "common.ok"), Data: data})
}

func fail(w http.ResponseWriter, r *http.Request, status, code int, message string, templateData ...map[string]any) {
	httpx.WriteJsonCtx(r.Context(), w, status, envelope{Code: code, Message: localized(r, message, templateData...)})
}

func failData(w http.ResponseWriter, r *http.Request, status, code int, message string, data any, templateData ...map[string]any) {
	httpx.WriteJsonCtx(r.Context(), w, status, envelope{Code: code, Message: localized(r, message, templateData...), Data: data})
}

func failHTTP(w http.ResponseWriter, r *http.Request, mapped apierrors.HTTPError) {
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
			cloned["Subject"] = localized(r, subjectKey)
			fail(w, r, mapped.Status, mapped.Code, mapped.Message, cloned)
			return
		}
	}
	fail(w, r, mapped.Status, mapped.Code, mapped.Message, data)
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	if r.Body != nil && strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(value); err != nil {
			fail(w, r, http.StatusBadRequest, apierrors.CodeBadRequest, "errors.bad_request")
			return false
		}
		return true
	}
	if err := httpx.ParseJsonBody(r, value); err != nil {
		fail(w, r, http.StatusBadRequest, apierrors.CodeBadRequest, "errors.bad_request")
		return false
	}
	return true
}

func currentUsername(ctx context.Context) string {
	value := ctx.Value(ctxkey.Username)
	username, _ := value.(string)
	return username
}

type updateEnabledRequest struct {
	Enabled bool `json:"enabled"`
}

type updateVisibleRequest struct {
	Visible bool `json:"visible"`
}

// parseEnabledFilter reads ?enabled=true|false. Unlike queryInt (meant for
// page/pageSize), only explicit boolean strings apply a filter; anything else
// means no filter.
func parseEnabledFilter(raw string) *bool {
	return parseEnabledQuery(strings.TrimSpace(raw))
}

// optionalEnabled parses ?enabled= for list endpoints. An empty value means no
// filter; only "true" and "false" are valid.
func optionalEnabled(value string) (*bool, bool) {
	parsed := parseEnabledQuery(strings.TrimSpace(value))
	if value = strings.TrimSpace(value); value != "" && parsed == nil {
		return nil, false
	}
	return parsed, true
}

func parseEnabledQuery(raw string) *bool {
	switch raw {
	case "":
		return nil
	case "true":
		v := true
		return &v
	case "false":
		v := false
		return &v
	default:
		return nil
	}
}
