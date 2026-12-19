package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/platform/mailer"
)

// stubSender only implements Send, so app.Context treats it as usable. It
// mirrors the test stubs used elsewhere without needing a database.
type stubSender struct{ configured bool }

func (s stubSender) Send(context.Context, mailer.Message) error { return nil }

func (s stubSender) Configured(context.Context) bool { return s.configured }

func TestMailStatusReportsConfiguredState(t *testing.T) {
	cases := []struct {
		name   string
		mailer mailer.Sender
		want   bool
	}{
		{name: "nil sender", mailer: nil, want: false},
		{name: "unconfigured sender", mailer: mailer.Unconfigured{}, want: false},
		{name: "configured sender", mailer: stubSender{configured: true}, want: true},
		{name: "disabled sender", mailer: stubSender{configured: false}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := &app.Context{Mailer: tc.mailer}
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/system/mail-status", nil)
			mailStatusHandler(ctx)(rec, req)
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
			if payload.Data.Configured != tc.want {
				t.Fatalf("configured = %v, want %v", payload.Data.Configured, tc.want)
			}
		})
	}
}

func TestTestMailTemplateRefusesWhenMailUnconfigured(t *testing.T) {
	ctx := &app.Context{Mailer: mailer.Unconfigured{}}
	rec := httptest.NewRecorder()
	req := mailTemplateRequest(http.MethodPost, "email_change_code", `{"to":"user@example.com","lang":"zh"}`)
	req.URL.Path = "/api/system/mail-templates/email_change_code/test"
	testMailTemplateHandler(ctx)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if body := decodeMailTemplateEnvelope(t, rec); body.Message != "errors.mail_not_configured" {
		t.Fatalf("message = %q", body.Message)
	}
}

func TestTestMailTemplateRejectsInvalidRecipientBeforeMailCheck(t *testing.T) {
	ctx := &app.Context{Mailer: mailer.Unconfigured{}}
	rec := httptest.NewRecorder()
	req := mailTemplateRequest(http.MethodPost, "email_change_code", `{"to":"not-an-email","lang":"zh"}`)
	req.URL.Path = "/api/system/mail-templates/email_change_code/test"
	testMailTemplateHandler(ctx)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if body := decodeMailTemplateEnvelope(t, rec); body.Message != "errors.email_invalid" {
		t.Fatalf("message = %q", body.Message)
	}
}
