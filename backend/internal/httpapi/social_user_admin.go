package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	apierrors "dragz-admin/backend/internal/pkg/errors"
	"dragz-admin/backend/internal/store"
)

// unbindUserSocialBindingHandler removes one social binding of a user from the
// 用户管理 edit drawer (formerly the standalone 社交用户 page). The guard is
// unchanged: an account without a usable password keeps its last binding,
// because that is the only way back in; the removal is recorded in the bind
// log. The :id segment is the owning user, so a stale drawer cannot delete a
// binding that has since moved to another account.
func unbindUserSocialBindingHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, okUser := pathID(r)
		bindingID, bindingErr := strconv.ParseUint(pathvarValue(r, "bindingId"), 10, 64)
		if !okUser || bindingErr != nil || bindingID == 0 {
			fail(w, r, http.StatusBadRequest, 40001, "errors.oauth_provider_id_invalid")
			return
		}
		allTenants := platformCaller(r, ctx)
		input, err := ctx.Tenants.AdminUnbindSocialUser(r.Context(), userID, bindingID, allTenants)
		if err != nil {
			switch {
			case errors.Is(err, store.ErrNotFound):
				fail(w, r, http.StatusNotFound, 40402, "errors.oauth_identity_not_found")
			case errors.Is(err, store.ErrOAuthLastMethod):
				fail(w, r, http.StatusConflict, 40903, "errors.oauth_identity_last_method")
			default:
				fail(w, r, http.StatusInternalServerError, apierrors.CodeInternal, "errors.social_user_unbind_failed")
			}
			return
		}
		input.TenantID, _ = ctxkey.TenantIDFrom(r.Context())
		recordSocialBindLog(ctx, r, input)
		annotateAudit(r, "unbind_oauth", "auth_provider", strconv.FormatUint(bindingID, 10))
		ok(w, r, map[string]bool{"success": true})
	}
}
