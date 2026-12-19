package httpapi

import (
	"encoding/json"
	"net/http"

	"dragz-admin/backend/internal/pkg/ctxkey"
	pkgi18n "dragz-admin/backend/internal/pkg/i18n"
)

// localizeText renders one stored preset text in the request language.
// Preset rows (seeded menus, roles, departments, configs, jobs, storage)
// store a message ID or an i18n message envelope in their text columns, so
// every reader gets their own language; admin-entered plain text is not a
// message ID and passes through unchanged.
func localizeText(r *http.Request, raw string) string {
	if raw == "" {
		return raw
	}
	translator, _ := r.Context().Value(ctxkey.Translator).(*pkgi18n.Translator)
	if translator == nil {
		return raw
	}
	return translator.LocalizeStored(r, raw)
}

// localizeList localises the given string fields of every object in items,
// including nested maps and slices. It round-trips through JSON because the
// list endpoints return heterogeneous store structs and the walk is uniform.
// Sizes are admin-list scale, so the extra allocation is negligible.
func localizeList(r *http.Request, items any, fields ...string) any {
	wanted := make(map[string]bool, len(fields))
	for _, field := range fields {
		wanted[field] = true
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return items
	}
	var doc any
	if json.Unmarshal(raw, &doc) != nil {
		return items
	}
	var walk func(node any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			for key, item := range value {
				if wanted[key] {
					if text, isText := item.(string); isText {
						value[key] = localizeText(r, text)
						continue
					}
				}
				walk(item)
			}
		case []any:
			for _, item := range value {
				walk(item)
			}
		}
	}
	walk(doc)
	return doc
}

// localizePluginMeta localises the plugin center's name/description. Plugin
// metadata is code-defined (not database rows), so the text columns hold the
// seed-language fallback and the request-language label is looked up by the
// stable plugin ID: "plugin.<id>.name" / "plugin.<id>.desc".
func localizePluginMeta(r *http.Request, pluginID, raw string, name bool) string {
	translator, _ := r.Context().Value(ctxkey.Translator).(*pkgi18n.Translator)
	if translator == nil {
		return raw
	}
	key := "plugin." + pluginID + ".desc"
	if name {
		key = "plugin." + pluginID + ".name"
	}
	if !translator.Has(key) {
		return raw
	}
	return translator.T(r, key)
}
