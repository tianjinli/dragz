package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

// AUDIT-500R-001: a handler that answered 2xx while the business transaction
// still rolled back (commit-stage failure, panic unwind) must not leave an
// audit row claiming success. The deferred write consults the tenant hook's
// verdict and records the anomaly instead.
func TestAuditWriteRecordsTxRollbackUnder2xx(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO sys_operation_log").
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), http.MethodPost,
			"/api/auth/change-password", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			// success = 0 despite the 2xx response, error code names the cause.
			int16(0), int32(http.StatusOK), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "tx_rolled_back", "",
		).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	ctx := &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db})}
	req := withUserContext(
		httptest.NewRequest(http.MethodPost, "/api/auth/change-password", nil),
		42, "admin",
	)
	recorder := &auditResponseWriter{ResponseWriter: httptest.NewRecorder(), status: http.StatusOK}
	ok(recorder, req, map[string]bool{"success": true})

	// The tenant hook rolled the transaction back, but the handler had already
	// written a 200 — exactly the commit-stage failure window.
	auditWrite(ctx, req, &store.OperationLogInput{
		Method: http.MethodPost, Path: "/api/auth/change-password", RequestID: "probe",
	}, recorder, time.Now(), &ctxkey.TxVerdict{})

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// No managed transaction (public/test routes): the write keeps the legacy
// status-only semantics.
func TestAuditWriteWithoutTxOutcomeKeepsStatusSemantics(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.MatchExpectationsInOrder(false)
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("0").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("true").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO sys_operation_log").
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), http.MethodPost,
			"/api/auth/change-password", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			int16(1), int32(http.StatusOK), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "", "",
		).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	ctx := &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db})}
	req := withUserContext(
		httptest.NewRequest(http.MethodPost, "/api/auth/change-password", nil),
		42, "admin",
	)
	recorder := &auditResponseWriter{ResponseWriter: httptest.NewRecorder(), status: http.StatusOK}
	ok(recorder, req, map[string]bool{"success": true})

	auditWrite(ctx, req, &store.OperationLogInput{
		Method: http.MethodPost, Path: "/api/auth/change-password", RequestID: "probe",
	}, recorder, time.Now(), nil)

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
