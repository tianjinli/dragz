package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/store"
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

func TestTestMailConfigRefusesDisabledAccount(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectQuery(`SELECT id, name, smtp_host`).
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "name", "smtp_host", "smtp_port", "encryption", "username",
			"password_encrypted", "sender_name", "sender_email",
			"is_default", "enabled", "updated_at",
		}).AddRow(7, "SMTP", "smtp.example.com", 465, "tls", "noreply@example.com", "", "", "", false, false, time.Now()))

	ctx := &app.Context{Auth: store.NewAuthRepository(&store.DB{DB: db})}
	req := pathvar.WithVars(
		httptest.NewRequest(http.MethodPost, "/api/system/mail-configs/7/test", nil),
		map[string]string{"id": "7"},
	)
	rec := httptest.NewRecorder()
	testMailConfigHandler(ctx)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if body := decodeMailTemplateEnvelope(t, rec); body.Message != "errors.mail_config_disabled" {
		t.Fatalf("message = %q", body.Message)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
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
