package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/store"
)

// The publish route must re-check the audience stored on the draft: a target
// disabled after the draft was saved would otherwise silently drop out.
func TestValidateNoticeAudienceRejectsStaleTarget(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("SELECT COUNT\\(\\*\\)").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	ctx := &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db})}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/system/notices/1/publish", nil)
	ok := validateNoticeAudience(ctx, rec, req, "notification", "user", json.RawMessage(`[42]`))
	if ok {
		t.Fatal("stale target was accepted")
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestValidateNoticeAudienceSkipsAnnouncements(t *testing.T) {
	ctx := &app.Context{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/system/notices/1/publish", nil)
	if !validateNoticeAudience(ctx, rec, req, "announcement", "all", nil) {
		t.Fatal("announcement should need no target check")
	}
}
