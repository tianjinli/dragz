package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"dragz-admin/backend/platform/mailer"
)

func TestRequestOrigin(t *testing.T) {
	cases := []struct {
		name    string
		origin  string
		proto   string
		fwdHost string
		host    string
		want    string
	}{
		{
			name:   "browser origin wins",
			origin: "http://localhost:5279/",
			host:   "127.0.0.1:5280",
			want:   "http://localhost:5279",
		},
		{
			name:   "https origin wins",
			origin: "https://admin.example.com",
			host:   "api.internal:5280",
			want:   "https://admin.example.com",
		},
		{
			name:    "forwarded host and proto",
			proto:   "https",
			fwdHost: "admin.example.com, proxy.internal",
			host:    "api.internal:5280",
			want:    "https://admin.example.com",
		},
		{
			name: "host fallback",
			host: "127.0.0.1:5280",
			want: "http://127.0.0.1:5280",
		},
		{
			name: "no host",
			want: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://example.com/api/tenant/invites", nil)
			r.Host = tc.host
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			if tc.fwdHost != "" {
				r.Header.Set("X-Forwarded-Host", tc.fwdHost)
			}
			if got := requestOrigin(r); got != tc.want {
				t.Fatalf("requestOrigin() = %q, want %q", got, tc.want)
			}
		})
	}

	if got := requestOrigin(nil); got != "" {
		t.Fatalf("requestOrigin(nil) = %q, want empty", got)
	}
}

func TestTestMailConfigUsesFormValues(t *testing.T) {
	saved := mailer.Config{Host: "smtp.saved.example.com", Port: 465, Username: "saved@example.com", Password: "saved-secret"}
	req := testMailRequest{
		To:         "admin@example.com",
		Host:       "smtp.new.example.com",
		Port:       "587",
		Encryption: "starttls",
		Username:   "new@example.com",
		Password:   "********",
	}
	cfg := testMailConfig(req, saved)
	if cfg.Host != "smtp.new.example.com" || cfg.Port != 587 || cfg.Encryption != "starttls" {
		t.Fatalf("form values not applied: %+v", cfg)
	}
	if cfg.From != "new@example.com" || cfg.Password != "saved-secret" {
		t.Fatalf("derived sender or masked password wrong: %+v", cfg)
	}

	req.Port = ""
	cfg = testMailConfig(req, saved)
	if cfg.Port != 465 {
		t.Fatalf("empty port did not fall back: %d", cfg.Port)
	}
	req.Port = "70000"
	if cfg = testMailConfig(req, saved); cfg.Port >= 0 {
		t.Fatalf("invalid port was accepted: %d", cfg.Port)
	}
}
