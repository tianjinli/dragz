package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"dragz-admin/backend/internal/store"
)

// Migration 047 moved dictionary type names from dicttype.<code> to
// dict.<code> so a type and its items share one namespace. Both readers must
// agree with the keys v_preset_entity offers on the translation page.
func TestLocalizeDictTypesUsesDictNamespace(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/system/dictionaries", nil)
	request.Header.Set("Accept-Language", "en")
	loader := &fakeTranslationLoader{values: map[string]string{
		"en|dict.mail_source":        "Mail Source",
		"en|dicttype.mail_source":    "Legacy Mail Source",
		"en|dict.mail_source.invite": "Invitation",
	}}

	types := localizeDictTypes(request, loader, []store.DictionaryType{
		{Code: "mail_source", Name: "邮件来源"},
	})

	if types[0].Name != "Mail Source" {
		t.Fatalf("type name = %q, want the dict.<code> translation", types[0].Name)
	}
	if len(loader.asked) != 1 || loader.asked[0] != "dict.mail_source" {
		t.Fatalf("loader was asked for %v, want exactly dict.mail_source", loader.asked)
	}
}

func TestLocalizeDictTypesFallsBackToChineseInSourceLanguage(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/system/dictionaries", nil)
	loader := &fakeTranslationLoader{values: map[string]string{
		"en|dict.mail_source": "Mail Source",
	}}

	types := localizeDictTypes(request, loader, []store.DictionaryType{
		{Code: "mail_source", Name: "邮件来源"},
	})

	if types[0].Name != "邮件来源" {
		t.Fatalf("type name = %q, want the stored Chinese name", types[0].Name)
	}
	if len(loader.asked) != 0 {
		t.Fatalf("loader was queried for %v in the source language", loader.asked)
	}
}

func TestLocalizeDictItemsUseTypeCodeInKey(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/system/dictionaries/9/items", nil)
	request.Header.Set("Accept-Language", "en")
	loader := &fakeTranslationLoader{values: map[string]string{
		"en|dict.mail_source.invite": "Invitation",
		"en|dict.other.invite":       "Wrong dictionary",
	}}

	items := localizeDictItems(request, loader, "mail_source", []store.DictionaryItem{
		{Value: "invite", Label: "邀请邮件"},
	})

	if items[0].Label != "Invitation" {
		t.Fatalf("item label = %q, want the dict.<code>.<value> translation", items[0].Label)
	}
	if len(loader.asked) != 1 || loader.asked[0] != "dict.mail_source.invite" {
		t.Fatalf("loader was asked for %v, want exactly dict.mail_source.invite", loader.asked)
	}
}
