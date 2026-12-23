package httpapi

import (
	"net/http"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/store"
)

// recordSocialBindLog appends one social binding event row. It fills the
// request-derived context (IP, user agent, acting operator) so call sites only
// state the business facts: event, provider snapshot, user and outcome.
//
// Logging is best-effort by design: OAuth sign-in must not fail because the
// insert did, so the error is deliberately discarded here. Provider config
// changes are NOT logged here — every provider create/update/delete/status
// route lands in the operation log through the generic audit middleware.
func recordSocialBindLog(ctx *app.Context, r *http.Request, in store.SocialBindLogInput) {
	if ctx == nil || ctx.Tenants == nil || r == nil {
		return
	}
	if in.IP == "" {
		in.IP = clientIP(r)
	}
	if in.UserAgent == "" {
		in.UserAgent = r.UserAgent()
	}
	if in.CreatedBy == 0 {
		if actor, ok := currentUserID(r.Context()); ok {
			in.CreatedBy = actor
		}
	}
	_ = ctx.Tenants.LogSocialBindLog(r.Context(), in)
}

// socialBindLogProvider turns a provider row into the snapshot fields shared by
// every binding event tied to that provider.
func socialBindLogProvider(provider store.AuthProvider) (uint64, string, string) {
	return provider.ID, provider.ProviderType, provider.Name
}
