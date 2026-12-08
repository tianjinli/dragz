package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientIPTrustBoundary(t *testing.T) {
	const publicPeer = "203.0.113.7:54321" // TEST-NET-3, never routed
	const proxyPeer = "10.0.0.2:54321"     // reverse proxy inside the network

	tests := []struct {
		name   string
		remote string
		xff    string
		realIP string
		want   string
	}{
		{
			name:   "direct public connection ignores spoofed XFF",
			remote: publicPeer,
			xff:    "198.51.100.9",
			realIP: "198.51.100.8",
			want:   "203.0.113.7",
		},
		{
			name:   "direct public connection ignores spoofed X-Real-IP",
			remote: publicPeer,
			realIP: "198.51.100.8",
			want:   "203.0.113.7",
		},
		{
			name:   "behind proxy takes rightmost XFF entry",
			remote: proxyPeer,
			xff:    "198.51.100.9, 198.51.100.10",
			want:   "198.51.100.10",
		},
		{
			name:   "behind proxy skips invalid XFF tail",
			remote: proxyPeer,
			xff:    "198.51.100.9, garbage",
			want:   "198.51.100.9",
		},
		{
			name:   "behind proxy falls back to X-Real-IP",
			remote: proxyPeer,
			realIP: "198.51.100.11",
			want:   "198.51.100.11",
		},
		{
			name:   "behind proxy without headers uses proxy address",
			remote: proxyPeer,
			want:   "10.0.0.2",
		},
		{
			name:   "loopback peer without headers",
			remote: "127.0.0.1:9999",
			want:   "127.0.0.1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
			r.RemoteAddr = tt.remote
			if tt.xff != "" {
				r.Header.Set("X-Forwarded-For", tt.xff)
			}
			if tt.realIP != "" {
				r.Header.Set("X-Real-IP", tt.realIP)
			}
			if got := clientIP(r); got != tt.want {
				t.Fatalf("clientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSanitizeRequestID(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"", ""},
		{"  abc-123  ", "abc-123"},
		{"ok\x01\x02control", "okcontrol"},
		{"0123456789012345678901234567890123456789012345678901234567890123456789", "0123456789012345678901234567890123456789012345678901234567890123"},
		{"ünïcode-移除", "ncode-"},
	}
	for _, tt := range tests {
		if got := sanitizeRequestID(tt.in); got != tt.want {
			t.Fatalf("sanitizeRequestID(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
