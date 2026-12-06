package httpapi

import "testing"

func TestAuditConfigValueRedactsSecrets(t *testing.T) {
	if got := auditConfigValue(true, "super-secret"); got != auditRedacted {
		t.Fatalf("secret value = %q, want %q", got, auditRedacted)
	}
	if got := auditConfigValue(false, "plain"); got != "plain" {
		t.Fatalf("plain value = %q, want plain", got)
	}
}

func TestUserAuditFieldsChangedIgnoresListedKeys(t *testing.T) {
	before := map[string]any{
		"email":    "a@example.com",
		"mobile":   "13800000000",
		"nickname": "Alice",
	}
	after := map[string]any{
		"email":    "b@example.com",
		"mobile":   "13900000000",
		"nickname": "Alice",
	}
	if userAuditFieldsChanged(before, after, "email", "mobile") {
		t.Fatal("expected only ignored contact fields to differ")
	}
	after["nickname"] = "Bob"
	if !userAuditFieldsChanged(before, after, "email", "mobile") {
		t.Fatal("expected nickname change to count")
	}
}
