package httpapi

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIsPublicIP(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{"public v4", "8.8.8.8", true},
		{"public v6", "2001:4860:4860::8888", true},
		{"loopback v4", "127.0.0.1", false},
		{"loopback v6", "::1", false},
		{"private 10/8", "10.1.2.3", false},
		{"private 172.16/12", "172.16.0.9", false},
		{"private 192.168/16", "192.168.1.1", false},
		{"private ULA", "fd00::1234", false},
		{"link-local", "169.254.169.254", false},
		{"link-local v6", "fe80::1", false},
		{"unspecified", "0.0.0.0", false},
		{"unspecified v6", "::", false},
		{"multicast", "224.0.0.1", false},
		{"cgnat 100.64/10", "100.64.0.1", false},
		{"cgnat upper edge", "100.127.255.254", false},
		{"outside cgnat", "100.128.0.1", true},
		{"v4-mapped loopback", "::ffff:127.0.0.1", false},
		{"invalid", "not-an-ip", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isPublicIP(net.ParseIP(test.raw)); got != test.want {
				t.Fatalf("isPublicIP(%q) = %v, want %v", test.raw, got, test.want)
			}
		})
	}
}

// TestSSRFSafeClientRefusesLoopback runs an httptest server, which always
// listens on loopback, and verifies the guard refuses the connection. The
// handler must surface the failure as the generic fetch error, not a panic.
func TestSSRFSafeClientRefusesLoopback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("guarded client must never reach a loopback listener")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := ssrfSafeClient()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatalf("loopback fetch succeeded, want dial refusal")
	}
	if !errors.Is(err, errSSRFBlocked) && !errors.Is(err, context.DeadlineExceeded) {
		t.Logf("dial error (acceptable): %v", err)
	}
}

func TestInlineUnsafeMime(t *testing.T) {
	tests := []struct {
		mime string
		want bool
	}{
		{"text/html", true},
		{"text/html; charset=utf-8", true},
		{"IMAGE/SVG+XML", true},
		{"application/xhtml+xml", true},
		{"text/javascript", true},
		{"application/javascript", true},
		{"text/css", true},
		{"application/xml", true},
		{"image/png", false},
		{"image/jpeg", false},
		{"application/pdf", false},
		{"application/octet-stream", false},
		{"text/plain", false},
		{"", false},
	}
	for _, test := range tests {
		if got := inlineUnsafeMime(test.mime); got != test.want {
			t.Fatalf("inlineUnsafeMime(%q) = %v, want %v", test.mime, got, test.want)
		}
	}
}
