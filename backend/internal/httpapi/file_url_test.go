package httpapi

import (
	"testing"

	"dragz-admin/backend/internal/store"
)

// FILE-HDR-001: the echoed public URL must not depend on Host / X-Forwarded-*
// headers, so systemPublicFileURL returns an origin-relative path the browser
// resolves against the current origin.
func TestSystemPublicFileURL(t *testing.T) {
	for _, tt := range []struct {
		id   uint64
		want string
	}{
		{1, "/api/system/files/1/content"},
		{42, "/api/system/files/42/content"},
		{1 << 40, "/api/system/files/1099511627776/content"},
	} {
		if got := systemPublicFileURL(tt.id); got != tt.want {
			t.Fatalf("systemPublicFileURL(%d) = %q, want %q", tt.id, got, tt.want)
		}
	}
}

func TestSystemStoragePublicURLPrefersCDN(t *testing.T) {
	config := store.StorageConfig{PublicBaseURL: "https://img.example.com"}
	if got := systemStoragePublicURL(config, "t1/2026/01/02/x.png", 42); got != "https://img.example.com/t1/2026/01/02/x.png" {
		t.Fatalf("CDN branch = %q", got)
	}
	config.PublicBaseURL = ""
	if got := systemStoragePublicURL(config, "t1/x.png", 42); got != "/api/system/files/42/content" {
		t.Fatalf("fallback branch = %q, want origin-relative proxy path", got)
	}
}
