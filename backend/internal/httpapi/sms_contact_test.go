package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/smstemplate"
)

func TestSmsStatusReportsConfiguredState(t *testing.T) {
	// A nil sender means no gateway is wired, so the profile page must treat
	// SMS as unavailable and keep mobile editing disabled.
	ctx := &app.Context{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/system/sms-status", nil)
	smsStatusHandler(ctx)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Data struct {
			Configured bool `json:"configured"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Data.Configured {
		t.Fatal("nil SMS sender must report configured=false")
	}
}

func TestMobileChangeSmsTemplateRegistered(t *testing.T) {
	def, ok := smstemplate.Get(smstemplate.CodeMobileChange)
	if !ok {
		t.Fatal("mobile_change_code template is not registered")
	}
	if !def.DisableLocked {
		t.Fatal("verification-code templates must not be disableable")
	}
	for _, name := range []string{"code", "expire_minutes", "site_name"} {
		if _, ok := def.Variable(name); !ok {
			t.Fatalf("template is missing variable %q", name)
		}
	}
	if def.DefaultContent["zh"] == "" || def.DefaultContent["en"] == "" {
		t.Fatal("template must ship both zh and en default content")
	}
}
