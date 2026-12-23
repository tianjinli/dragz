package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	platformhttpx "dragz-admin/backend/platform/httpx"
)

func pathvarValue(r *http.Request, key string) string {
	return pathvar.Vars(r)[key]
}

// envelope is kept as an alias so tests in this package can decode responses
// without importing the platform package; the wire shape lives in one place.
type envelope = platformhttpx.Envelope

// The response helpers below are thin wrappers around platform/httpx, which is
// also what plugins use. Keeping one implementation means the core API and a
// plugin can never answer with a different envelope or error code.

func ok(w http.ResponseWriter, r *http.Request, data any) {
	platformhttpx.OK(w, r, data)
}

func fail(w http.ResponseWriter, r *http.Request, status, code int, message string, templateData ...map[string]any) {
	platformhttpx.Fail(w, r, status, code, message, templateData...)
}

func failData(w http.ResponseWriter, r *http.Request, status, code int, message string, data any, templateData ...map[string]any) {
	platformhttpx.FailData(w, r, status, code, message, data, templateData...)
}

func failHTTP(w http.ResponseWriter, r *http.Request, mapped apierrors.HTTPError) {
	platformhttpx.FailHTTP(w, r, mapped)
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	return platformhttpx.Decode(w, r, value)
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
