package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/internal/store"
)

// Unclassified mutations are skipped instead of landing in sys_operation_log
// under a generic module; the response itself is untouched.
func TestAuditRouteSkipsRowWithoutCatalogueModule(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	ctx := &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db})}
	req := withUserContext(
		httptest.NewRequest(http.MethodPost, "/api/alpha/custom", nil),
		42, "admin",
	)
	called := false
	handler := auditRoute(ctx, plugin.Route{
		Method: http.MethodPost, Path: "/api/alpha/custom",
	}, func(w http.ResponseWriter, r *http.Request) {
		called = true
		ok(w, r, map[string]bool{"success": true})
	})
	rec := httptest.NewRecorder()
	handler(rec, req)
	ctx.Close()

	if !called || rec.Code != http.StatusOK {
		t.Fatalf("handler did not run normally: called=%v status=%d", called, rec.Code)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected audit insert: %v", err)
	}
}

// Handlers may refine the action after auditRoute computed it; the final write
// still refuses out-of-catalogue codes.
func TestAuditWriteSkipsOutOfCatalogueAnnotation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	ctx := &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db})}
	req := withUserContext(
		httptest.NewRequest(http.MethodDelete, "/api/system/users/7/social-bindings/3", nil),
		42, "admin",
	)
	recorder := &auditResponseWriter{ResponseWriter: httptest.NewRecorder(), status: http.StatusOK}
	auditWrite(ctx, req, &store.OperationLogInput{
		Module: "system.user", Action: "bogus_action",
		Method: http.MethodDelete, Path: "/api/system/users/7/social-bindings/3",
	}, recorder, time.Now(), nil)

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected audit insert: %v", err)
	}
}
