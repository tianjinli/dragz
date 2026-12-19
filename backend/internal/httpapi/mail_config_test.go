package httpapi

import (
	"net/http/httptest"
	"testing"
)

func TestValidateMailConfig(t *testing.T) {
	base := saveMailConfigRequest{
		Name: "主 SMTP", SmtpHost: "smtp.example.com", SmtpPort: 465,
		Encryption: "tls", Username: "noreply@example.com", Password: "secret",
	}
	tests := []struct {
		name   string
		mutate func(*saveMailConfigRequest)
		want   bool
	}{
		{name: "valid", mutate: func(*saveMailConfigRequest) {}, want: true},
		{name: "missing name", mutate: func(r *saveMailConfigRequest) { r.Name = " " }},
		{name: "missing host", mutate: func(r *saveMailConfigRequest) { r.SmtpHost = "" }},
		{name: "missing username", mutate: func(r *saveMailConfigRequest) { r.Username = " " }},
		{name: "empty password allowed", mutate: func(r *saveMailConfigRequest) { r.Password = "" }, want: true},
		{name: "sender email optional", mutate: func(r *saveMailConfigRequest) { r.SenderEmail = "team@example.com"; r.SenderName = "平台通知" }, want: true},
		{name: "bad sender email", mutate: func(r *saveMailConfigRequest) { r.SenderEmail = "not-an-email" }},
		{name: "bad port", mutate: func(r *saveMailConfigRequest) { r.SmtpPort = 70000 }},
		{name: "bad encryption", mutate: func(r *saveMailConfigRequest) { r.Encryption = "plain" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := base
			tc.mutate(&req)
			r := httptest.NewRequest("POST", "/api/system/mail-configs", nil)
			w := httptest.NewRecorder()
			if got := validateMailConfig(w, r, req); got != tc.want {
				t.Fatalf("validateMailConfig = %v, want %v (status %d)", got, tc.want, w.Code)
			}
		})
	}
}

func TestMailConfigInputTrimsText(t *testing.T) {
	input := mailConfigInput(saveMailConfigRequest{
		Name: " 主 SMTP ", SmtpHost: " smtp.example.com ", SmtpPort: 587,
		Encryption: "starttls", Username: " noreply@example.com ",
		Password: "cipher", IsDefault: true, Enabled: true,
	}, "cipher")
	if input.Name != "主 SMTP" || input.SmtpHost != "smtp.example.com" ||
		input.Username != "noreply@example.com" {
		t.Fatalf("input not trimmed: %+v", input)
	}
	if input.PasswordEncrypted != "cipher" || !input.IsDefault || !input.Enabled {
		t.Fatalf("input lost values: %+v", input)
	}
}
