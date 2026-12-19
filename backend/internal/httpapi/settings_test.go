package httpapi

import (
	"testing"

	"dragz-admin/backend/internal/store"
)

func TestValidOAuthURL(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  bool
	}{
		{name: "https", value: "https://accounts.example.com/oauth/token", want: true},
		{name: "local development", value: "http://127.0.0.1:5280/api/auth/oauth/1/callback", want: true},
		{name: "missing scheme", value: "accounts.example.com/oauth", want: false},
		{name: "unsupported scheme", value: "file:///etc/passwd", want: false},
		{name: "credentials", value: "https://user:pass@example.com/token", want: false},
		{name: "fragment", value: "https://example.com/token#secret", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := validOAuthURL(test.value); got != test.want {
				t.Fatalf("validOAuthURL(%q) = %v, want %v", test.value, got, test.want)
			}
		})
	}
}

func TestConfigValueErrorKey(t *testing.T) {
	number := store.ConfigItem{ValueType: "number"}
	str := store.ConfigItem{ValueType: "string"}
	boolean := store.ConfigItem{ValueType: "boolean"}
	tests := []struct {
		name     string
		metadata store.ConfigItem
		key      string
		value    string
		want     string
	}{
		{name: "number ok", metadata: number, key: "notice.revokeWindowMinutes", value: "30", want: ""},
		{name: "revoke unlimited", metadata: number, key: "notice.revokeWindowMinutes", value: "0", want: ""},
		{name: "revoke negative", metadata: number, key: "notice.revokeWindowMinutes", value: "-1", want: "errors.validation"},
		{name: "revoke too high", metadata: number, key: "notice.revokeWindowMinutes", value: "525601", want: "errors.validation"},
		{name: "number wrong type", metadata: number, key: "notice.revokeWindowMinutes", value: "abc", want: "errors.config_type_mismatch"},
		{name: "boolean ok", metadata: boolean, key: "x.enabled", value: "true", want: ""},
		{name: "string accepts anything", metadata: str, key: "system.companyName", value: "Acme", want: ""},
		{name: "password min length low", metadata: number, key: "security.password.minLength", value: "6", want: "errors.password_min_length_invalid"},
		{name: "password min length ok", metadata: number, key: "security.password.minLength", value: "12", want: ""},
		{name: "captcha type out of range", metadata: number, key: "security.captcha.type", value: "4", want: "errors.captcha_type_invalid"},
		{name: "invite ttl high", metadata: number, key: "security.inviteTtlHours", value: "721", want: "errors.validation"},
		{name: "invite ttl ok", metadata: number, key: "security.inviteTtlHours", value: "72", want: ""},
		{name: "purge days low", metadata: number, key: "system.scheduledPurgeDays", value: "0", want: "errors.validation"},
		{name: "purge days high", metadata: number, key: "system.scheduledPurgeDays", value: "731", want: "errors.validation"},
		{name: "purge days ok", metadata: number, key: "system.scheduledPurgeDays", value: "730", want: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := configValueErrorKey(test.metadata, test.key, test.value); got != test.want {
				t.Fatalf("configValueErrorKey(%q, %q) = %q, want %q", test.key, test.value, got, test.want)
			}
		})
	}
}

func TestStorageBytesToLimitMb(t *testing.T) {
	const mib = 1 << 20
	tests := []struct {
		name  string
		bytes uint64
		want  int
	}{
		{name: "unset means no ceiling", bytes: 0, want: 0},
		{name: "whole MiB", bytes: 100 * mib, want: 100},
		{name: "rounds up so the hint never understates", bytes: 20*mib + 1, want: 21},
		{name: "one byte", bytes: 1, want: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := storageBytesToLimitMb(test.bytes); got != test.want {
				t.Fatalf("storageBytesToLimitMb(%d) = %d, want %d", test.bytes, got, test.want)
			}
		})
	}
}
