package errors

import (
	"net/http"
	"testing"

	"dragz-admin/backend/internal/store"
)

func TestMapSettingsMapsSmsInvariantErrors(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		wantStatus  int
		wantCode    int
		wantMessage string
	}{
		{
			name:        "default protected",
			err:         store.ErrDefaultSmsConfig,
			wantStatus:  http.StatusConflict,
			wantCode:    CodeConflict,
			wantMessage: "errors.sms_config_default_protected",
		},
		{
			name:        "disabled default",
			err:         store.ErrDefaultSmsDisabled,
			wantStatus:  http.StatusConflict,
			wantCode:    CodeConflict,
			wantMessage: "errors.sms_config_default_requires_enabled",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := MapSettings(tc.err)
			if got.Status != tc.wantStatus || got.Code != tc.wantCode || got.Message != tc.wantMessage {
				t.Fatalf("MapSettings(%v) = %+v, want status=%d code=%d message=%q",
					tc.err, got, tc.wantStatus, tc.wantCode, tc.wantMessage)
			}
		})
	}
}
