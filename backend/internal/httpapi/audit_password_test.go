package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/internal/store"
)

// Password handlers label the operation-log row the audit middleware already
// writes for every POST. That keeps one row per request while making a self
// change distinguishable from an administrator reset.
func TestAuditRouteRecordsPasswordActionAnnotation(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectExec("INSERT INTO sys_operation_log").
		WithArgs(
			uint64(42), "admin", "auth.password", "change_password", sqlmock.AnyArg(), http.MethodPost,
			"/api/auth/change-password", "password", "42", "", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			int16(1), int32(http.StatusOK), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "", "",
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	ctx := &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db})}
	req := withUserContext(
		httptest.NewRequest(http.MethodPost, "/api/auth/change-password", nil),
		42, "admin",
	)
	handler := auditRoute(ctx, plugin.Route{
		Method: http.MethodPost, Path: "/api/auth/change-password",
		AuditModule: "auth.password", AuditAction: "change_password",
	}, func(w http.ResponseWriter, r *http.Request) {
		annotateAudit(r, "change_password", "password", "42")
		ok(w, r, map[string]bool{"success": true})
	})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
