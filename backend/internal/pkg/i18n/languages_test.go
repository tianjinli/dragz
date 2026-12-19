package i18n

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func requestWithLanguage(header string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/system/menus", nil)
	if header != "" {
		r.Header.Set("Accept-Language", header)
	}
	return r
}

func TestLangResolvesSupportedLanguages(t *testing.T) {
	cases := []struct {
		header string
		want   string
	}{
		{"", SourceLanguage},
		{"zh-CN", SourceLanguage},
		{"zh", SourceLanguage},
		{"en-US", "en"},
		{"en", "en"},
		{"en-GB", "en"},
		// The header is ordered by weight, not by position.
		{"zh-CN,en-US;q=0.9", SourceLanguage},
		{"zh-CN;q=0.8,en-US;q=0.9", "en"},
		// Languages outside the two shipped languages fall back to Chinese.
		{"ja-JP", SourceLanguage},
		{"ja-JP,en-US;q=0.9", "en"},
		{"de-DE,de;q=0.9,en;q=0.8", "en"},
		// q=0 means "not acceptable".
		{"en;q=0", SourceLanguage},
	}
	for _, testCase := range cases {
		if got := Lang(requestWithLanguage(testCase.header)); got != testCase.want {
			t.Errorf("Lang(%q) = %q, want %q", testCase.header, got, testCase.want)
		}
	}
}

func TestResolveAcceptsPageFieldKeys(t *testing.T) {
	// The translation page names its Chinese column zhCN. That string is not a
	// BCP-47 tag, and rejecting it is what surfaces as "不支持的语言".
	cases := map[string]string{
		"zhCN": "zh", "zhcn": "zh", "zh-CN": "zh", "zh": "zh",
		"enUS": "en", "enus": "en", "en-US": "en", "en": "en",
	}
	for tag, want := range cases {
		got, ok := Resolve(tag)
		if !ok || got != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q, true", tag, got, ok, want)
		}
	}
	if _, ok := Resolve("ja"); ok {
		t.Fatal("Resolve(ja) was accepted")
	}
	if IsTarget("zhCN") {
		t.Fatal("zhCN is the source language, not a translation target")
	}
}

func TestIsTargetExcludesSourceLanguage(t *testing.T) {
	if IsTarget(SourceLanguage) {
		t.Fatalf("IsTarget(%q) = true, the source language is not a translation target", SourceLanguage)
	}
	if !IsTarget("en") || !IsTarget("en-US") {
		t.Fatal("IsTarget rejected English")
	}
	for _, code := range []string{"", "xx", "ja", "de"} {
		if IsTarget(code) {
			t.Errorf("IsTarget(%q) = true for an unregistered language", code)
		}
	}
}
