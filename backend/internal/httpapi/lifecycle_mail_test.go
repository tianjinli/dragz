package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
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
