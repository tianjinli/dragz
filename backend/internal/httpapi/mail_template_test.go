package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/app"
)

func decodeMailTemplateEnvelope(t *testing.T, recorder *httptest.ResponseRecorder) envelope {
	t.Helper()
	var body envelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
	}
	return body
}

func mailTemplateRequest(method, code, body string) *http.Request {
	req := httptest.NewRequest(method, "/api/system/mail-templates/"+code, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return pathvar.WithVars(req, map[string]string{"code": code})
}

func TestSetMailTemplateEnabledRejectsDisableLocked(t *testing.T) {
	ctx := &app.Context{}
	rec := httptest.NewRecorder()
	req := mailTemplateRequest(http.MethodPut, "email_change_code", `{"enabled":false}`)
	setMailTemplateEnabledHandler(ctx)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	body := decodeMailTemplateEnvelope(t, rec)
	if body.Message != "errors.mail_template_disable_locked" {
		t.Fatalf("message = %q", body.Message)
	}
}

func TestSaveMailTemplateContentRejectsEmptyBody(t *testing.T) {
	ctx := &app.Context{}
	rec := httptest.NewRecorder()
	req := mailTemplateRequest(http.MethodPut, "email_change_code",
		`{"lang":"zh","subject":"s","content":"<script>alert(1)</script>","textContent":"x"}`)
	saveMailTemplateContentHandler(ctx)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if body := decodeMailTemplateEnvelope(t, rec); body.Message != "errors.mail_template_content_invalid" {
		t.Fatalf("message = %q", body.Message)
	}
}

func TestSaveMailTemplateContentRejectsUnknownLang(t *testing.T) {
	ctx := &app.Context{}
	rec := httptest.NewRecorder()
	req := mailTemplateRequest(http.MethodPut, "email_change_code",
		`{"lang":"fr","subject":"s","content":"<p>x</p>","textContent":"x"}`)
	saveMailTemplateContentHandler(ctx)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if body := decodeMailTemplateEnvelope(t, rec); body.Message != "errors.mail_template_lang_invalid" {
		t.Fatalf("message = %q", body.Message)
	}
}

func TestPreviewMailTemplateUsesMockVariables(t *testing.T) {
	ctx := &app.Context{}
	rec := httptest.NewRecorder()
	req := mailTemplateRequest(http.MethodPost, "email_change_code", `{"lang":"zh"}`)
	previewMailTemplateHandler(ctx)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Data struct {
			Subject  string `json:"subject"`
			HTMLBody string `json:"htmlBody"`
			TextBody string `json:"textBody"`
			Lang     string `json:"lang"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Data.Lang != "zh" || payload.Data.Subject == "" {
		t.Fatalf("unexpected preview: %+v", payload.Data)
	}
	if !strings.Contains(payload.Data.HTMLBody, "123456") || !strings.Contains(payload.Data.TextBody, "123456") {
		t.Fatalf("mock verification code missing from preview: %s", payload.Data.HTMLBody)
	}
}

func TestPreviewMailTemplateInviteKeepsTrustedLink(t *testing.T) {
	ctx := &app.Context{}
	rec := httptest.NewRecorder()
	req := mailTemplateRequest(http.MethodPost, "tenant_member_invite", `{"lang":"en"}`)
	previewMailTemplateHandler(ctx)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "https://example.com/auth/invite/demo-token") {
		t.Fatalf("invite link missing from preview: %s", rec.Body.String())
	}
}

func TestResetMailTemplateRejectsUnknownLang(t *testing.T) {
	ctx := &app.Context{}
	rec := httptest.NewRecorder()
	req := mailTemplateRequest(http.MethodPost, "tenant_member_invite", `{"lang":"fr"}`)
	resetMailTemplateHandler(ctx)(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if body := decodeMailTemplateEnvelope(t, rec); body.Message != "errors.mail_template_lang_invalid" {
		t.Fatalf("message = %q", body.Message)
	}
}

func TestGetMailTemplateContentRejectsUnknownCode(t *testing.T) {
	ctx := &app.Context{}
	rec := httptest.NewRecorder()
	req := mailTemplateRequest(http.MethodGet, "no_such_template", "")
	getMailTemplateContentHandler(ctx)(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
