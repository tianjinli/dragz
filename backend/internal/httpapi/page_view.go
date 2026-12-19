package httpapi

import (
	"net/http"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

type pageViewRequest struct {
	Path string `json:"path"`
}

func recordPageViewHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, valid := currentUserID(r.Context())
		if !valid || userID == 0 {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.invalid_session")
			return
		}
		var req pageViewRequest
		if !decode(w, r, &req) {
			return
		}
		tenantID, _ := ctxkey.TenantIDFrom(r.Context())
		if err := ctx.Auth.RecordPageView(r.Context(), store.PageViewInput{
			TenantID:  tenantID,
			UserID:    userID,
			Path:      req.Path,
			IP:        clientIP(r),
			UserAgent: r.UserAgent(),
		}); err != nil {
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		ok(w, r, map[string]any{"recorded": true})
	}
}
