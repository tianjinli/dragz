package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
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
			var body envelope
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if body.Message != "errors.notice_publish_at_invalid" {
				t.Fatalf("message = %q, want errors.notice_publish_at_invalid", body.Message)
			}
		})
	}
}
