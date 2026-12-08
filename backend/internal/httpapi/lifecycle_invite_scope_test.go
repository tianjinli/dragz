package httpapi

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

// The invite route bypasses UpdateMember, so it must not be easier to mint a
// tenant administrator there than it is through the member editor. A caller
// restricted to one department must be refused before any invite is written.
func TestCreateInviteRefusesTenantAdminPromotionOutsideFullScope(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT m.department_id, u.is_super_admin")).
		WithArgs(sqlmock.AnyArg(), int64(42)).
		WillReturnRows(sqlmock.NewRows([]string{"department_id", "is_super_admin"}).AddRow(int64(10), false))
	mock.ExpectQuery(regexp.QuoteMeta("SELECT r.id, r.data_scope FROM sys_user_role ur")).
		WithArgs(uint64(42), uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "data_scope"}).AddRow(int64(5), int16(2)))

	ctx := &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db})}
	req := httptest.NewRequest(http.MethodPost, "/api/tenant/invites", strings.NewReader(
		`{"email":"new@example.com","roleIds":[5],"isTenantAdmin":true}`,
	))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(ctxkey.WithTenantID(ctxkey.WithUserID(req.Context(), 42), 7))
	rec := httptest.NewRecorder()

	createInviteHandler(ctx)(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s, want 403", rec.Code, rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
