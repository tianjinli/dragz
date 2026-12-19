package httpapi

import (
	"net/http"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
)

func dashboardHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, _ := currentUserID(r.Context())
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		// The existing super-admin check drives the scope: platform admins see
		// every tenant, other accounts only their current tenant.
		allTenants := platformCaller(r, ctx)
		summary, trend, err := ctx.Auth.Dashboard(r.Context(), userID, tenantID, allTenants)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.dashboard_load_failed")
			return
		}
		access, err := ctx.Auth.DashboardAccess(r.Context())
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.dashboard_load_failed")
			return
		}
		// Workbench recent/last login used to hit /system/logs/login and 403 for
		// accounts without system:login-log:query. Keep a trimmed copy here.
		recent, err := ctx.Auth.DashboardRecentLogins(r.Context(), 8)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.dashboard_load_failed")
			return
		}
		lastLogin, err := ctx.Auth.DashboardLastLogin(r.Context(), userID)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.dashboard_load_failed")
			return
		}
		ok(w, r, map[string]any{
			"summary": summary, "loginTrend": trend, "access": access,
			"recentLogins": recent, "lastLogin": lastLogin,
		})
	}
}
