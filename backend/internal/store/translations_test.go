package store

import "testing"

func TestNormalizeTranslationNamespace(t *testing.T) {
	tests := []struct {
		raw  string
		want string
		ok   bool
	}{
		{raw: "", want: "", ok: true},
		{raw: "  ", want: "", ok: true},
		{raw: "menu", want: "menu", ok: true},
		{raw: " perm ", want: "perm", ok: true},
		{raw: "dict", want: "dict", ok: true},
		{raw: "role", want: "role", ok: false},
		{raw: "dicttype", want: "dicttype", ok: false},
		{raw: "unknown", want: "unknown", ok: false},
		{raw: "Menu", want: "Menu", ok: false},
	}
	for _, tt := range tests {
		got, ok := NormalizeTranslationNamespace(tt.raw)
		if got != tt.want || ok != tt.ok {
			t.Fatalf("NormalizeTranslationNamespace(%q) = %q, %v; want %q, %v",
				tt.raw, got, ok, tt.want, tt.ok)
		}
	}
}

func TestSplitTranslationKey(t *testing.T) {
	tests := []struct {
		translationCode string
		namespace       string
		code            string
		remark          bool
		ok              bool
	}{
		{translationCode: "menu.dashboard", namespace: "menu", code: "dashboard", ok: true},
		{translationCode: "perm.system:user:create", namespace: "perm", code: "system:user:create", ok: true},
		{translationCode: "role.admin", namespace: "role", code: "admin", ok: true},
		{translationCode: "role.admin.remark", namespace: "role", code: "admin", remark: true, ok: true},
		{translationCode: "dept.root", namespace: "dept", code: "root", ok: true},
		{translationCode: "post.dev.remark", namespace: "post", code: "dev", remark: true, ok: true},
		// Codes may hold dots of their own; only the trailing .remark is special.
		{translationCode: "job.report.daily", namespace: "job", code: "report.daily", ok: true},
		{translationCode: "storage.s3", namespace: "storage", code: "s3", ok: true},
		// A code may read like a suffix; only a trailing one after a code counts.
		{translationCode: "role.remark", namespace: "role", code: "remark", ok: true},
		// Unknown namespaces split fine; writeSourceText is what refuses them.
		{translationCode: "role.", ok: false},
		{translationCode: ".admin", ok: false},
		{translationCode: "nodothere", ok: false},
	}
	for _, tt := range tests {
		namespace, code, remark, ok := splitTranslationKey(tt.translationCode)
		if namespace != tt.namespace || code != tt.code || remark != tt.remark || ok != tt.ok {
			t.Fatalf("splitTranslationKey(%q) = %q, %q, %v, %v; want %q, %q, %v, %v",
				tt.translationCode, namespace, code, remark, ok, tt.namespace, tt.code, tt.remark, tt.ok)
		}
	}
}
