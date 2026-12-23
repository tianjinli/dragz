package httpapi

import (
	"context"
	"net/http"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/httpapi/svc"
	"dragz-admin/backend/internal/pkg/ctxkey"
	platformhttpx "dragz-admin/backend/platform/httpx"
)

func logicContext(ctx *app.Context) *svc.ServiceContext {
	return svc.NewServiceContext(ctx)
}

// localizeHook injects the request-scoped Translator into the request
// context so localized() works without any package-level state. Applied to
// every route (public and protected) by kernel.Register.
func localizeHook(ctx *app.Context) func(next http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if ctx.Translator != nil {
				r = r.WithContext(context.WithValue(r.Context(), ctxkey.Translator, ctx.Translator))
			}
			next(w, r)
		}
	}
}

func localized(r *http.Request, message string, templateData ...map[string]any) string {
	return platformhttpx.Localized(r, message, templateData...)
}

// localizedStored renders a DB text column that holds a message ID or a
// pkgi18n.StoredMessage envelope (see i18n.StoredMessage).
func localizedStored(r *http.Request, raw string) string {
	return platformhttpx.LocalizedStored(r, raw)
}

func withUserContext(r *http.Request, userID uint64, username string) *http.Request {
	requestContext := ctxkey.WithUserID(r.Context(), userID)
	requestContext = context.WithValue(requestContext, ctxkey.Username, username)
	return r.WithContext(requestContext)
}
