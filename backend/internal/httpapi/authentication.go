package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
)

func authenticate(ctx *app.Context, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(header) < 8 || !strings.EqualFold(header[:7], "Bearer ") {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.unauthorized")
			return
		}
		value := strings.TrimSpace(header[7:])
		claims, err := ctx.Tokens.ValidateAccess(value)
		if err != nil {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.unauthorized")
			return
		}
		user, err := ctx.Auth.FindUserByID(r.Context(), claims.UserID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				fail(w, r, http.StatusUnauthorized, 40100, "errors.unauthorized")
				return
			}
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		if user.Status != 1 || user.TokenVersion != claims.TokenVersion {
			fail(w, r, http.StatusUnauthorized, 40100, "errors.unauthorized")
			return
		}
		request := withClaimedTenant(r, claims.UserID, claims.Username, claims.TenantID)
		if claims.ImpersonationID != 0 {
			// AUDIT-TENANT-004: the tenant resolve re-checks this grant on
			// every request, so revoking the row cuts the token immediately.
			request = request.WithContext(ctxkey.WithImpersonationID(request.Context(), claims.ImpersonationID))
		}
		request = request.WithContext(ctxkey.WithMustChangePassword(request.Context(), user.MustChangePassword))
		next(w, request)
	}
}
