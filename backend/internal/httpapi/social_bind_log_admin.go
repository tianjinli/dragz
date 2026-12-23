package httpapi

import (
	"net/http"

	"dragz-admin/backend/internal/app"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/store"
)

// listSocialBindLogsHandler serves the "绑定日志" page under 运维审计.
// A super-admin reads through the bypass handle (all tenants + platform
// events); a tenant admin only sees rows scoped to their tenant by RLS.
func listSocialBindLogsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		page, pageSize := queryInt(query.Get("page"), 1), queryInt(query.Get("pageSize"), 20)
		items, total, err := ctx.Tenants.ListSocialBindLogs(r.Context(), store.SocialBindLogFilter{
			Event:        query.Get("event"),
			ProviderType: query.Get("providerType"),
			Success:      query.Get("success"),
			Keyword:      query.Get("keyword"),
			Page:         page,
			PageSize:     pageSize,
			AllTenants:   platformCaller(r, ctx),
		})
		if err != nil {
			fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.social_bind_log_list_failed")
			return
		}
		// Locations are stored as ipgeo message ids; localize before returning.
		for i := range items {
			items[i].Location = localizedStored(r, items[i].Location)
		}
		ok(w, r, map[string]any{"items": items, "total": total, "page": page, "pageSize": pageSize})
	}
}
