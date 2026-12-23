package notice

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/httpx"
)

func TestValidateNoticePublishAt(t *testing.T) {
	future := time.Now().Add(time.Hour)
	past := time.Now().Add(-time.Minute)
	tests := []struct {
		name  string
		at    *time.Time
		valid bool
	}{
		{name: "unset is allowed", at: nil, valid: true},
		{name: "past is rejected", at: &past, valid: false},
		{name: "future is allowed", at: &future, valid: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := saveNoticeRequest{
				Title:      "title",
				NoticeType: "announcement",
				Priority:   "normal",
				Content:    "body",
				PublishAt:  tc.at,
			}
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/api/system/notices", nil)
			// Announcements return before target validation, so no store is needed.
			if got := validateNotice(nil, w, r, req); got != tc.valid {
				t.Fatalf("validateNotice() = %v, want %v", got, tc.valid)
			}
			if tc.valid {
				if w.Code != http.StatusOK {
					t.Fatalf("status = %d, want 200", w.Code)
				}
				return
			}
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", w.Code)
			}
			var body httpx.Envelope
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if body.Message != "errors.notice_publish_at_invalid" {
				t.Fatalf("message = %q, want errors.notice_publish_at_invalid", body.Message)
			}
		})
	}
}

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
