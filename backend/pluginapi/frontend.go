package pluginapi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// PageMapEntry is one admin page-map entry contributed by a plugin.
//
// Module is relative to frontend/admin/src/pages (no "@/pages/" prefix), e.g.
// "system/notice/my-messages"; Component is the key in pageMap, which for menu
// pages is the sys_menu.component value and for fixed routes is the synthetic
// key the shell looks up (e.g. "/system/message/index").
type PageMapEntry struct {
	Component string `json:"component"`
	Module    string `json:"module"`
	Export    string `json:"export"`
}

var pageMapEntryPattern = regexp.MustCompile(`'([^']+)'\s*:\s*named\(\(\)\s*=>\s*import\('@/pages/([^']+)'\),\s*'([^']+)'\)`)

// scanPageMapEntries finds every page-map entry whose module lives under one
// of pageDirs (e.g. "system/notice"). A plugin can own more than one entry in
// the same directory: the menu page plus fixed routes the shell looks up
// directly (the inbox at /system/message/index).
func scanPageMapEntries(pageMapPath string, pageDirs []string) ([]PageMapEntry, error) {
	raw, err := os.ReadFile(pageMapPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var entries []PageMapEntry
	for _, match := range pageMapEntryPattern.FindAllStringSubmatch(string(raw), -1) {
		component, module, export := match[1], match[2], match[3]
		for _, dir := range pageDirs {
			if module == dir || strings.HasPrefix(module, dir+"/") {
				entries = append(entries, PageMapEntry{Component: component, Module: module, Export: export})
				break
			}
		}
	}
	return entries, nil
}

// writePageMapFile writes the plugin's page-map entries next to the frontend
// pages so assemble can restore every entry the plugin owned without guessing
// from the component path.
func writePageMapFile(path string, entries []PageMapEntry) error {
	if len(entries) == 0 {
		return nil
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

// loadPageMapEntries returns the entries to patch at assemble time: the ones
// recorded at pack time when present, plus a fallback entry for any manifest
// component the recording did not cover (older packages, or a page that had
// not been wired into the host page-map when it was packed).
func loadPageMapEntries(pkgRoot string, manifest Manifest) ([]PageMapEntry, error) {
	var entries []PageMapEntry
	recorded, err := os.ReadFile(filepath.Join(pkgRoot, FrontendPageMapFile))
	if err == nil {
		if err := json.Unmarshal(recorded, &entries); err != nil {
			return nil, fmt.Errorf("assemble: parse %s: %w", FrontendPageMapFile, err)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		seen[entry.Component] = true
	}
	exportName := exportNameFromID(manifest.ID)
	for _, component := range manifest.Components {
		if seen[component] {
			continue
		}
		pageRel, err := componentToPageDir(component)
		if err != nil {
			return nil, err
		}
		entries = append(entries, PageMapEntry{Component: component, Module: pageRel, Export: exportName})
	}
	return entries, nil
}

// PatchPluginUI registers a plugin's plugin-ui.tsx default export in the
// admin plugin UI registry (src/plugins/registry.tsx). Idempotent: an already
// registered module is left untouched.
func PatchPluginUI(registryPath, id, pageDir string) error {
	data, err := os.ReadFile(registryPath)
	if err != nil {
		return fmt.Errorf("plugin ui registry: %w", err)
	}
	src := strings.ReplaceAll(string(data), "\r\n", "\n")
	spec := "@/pages/" + filepath.ToSlash(pageDir) + "/plugin-ui"
	if strings.Contains(src, "'"+spec+"'") {
		return nil
	}
	const importMarker = "// scaffold:imports"
	if !strings.Contains(src, importMarker) {
		return fmt.Errorf("%s: missing %q marker", registryPath, importMarker)
	}
	ident := id + "PluginUI"
	importLine := fmt.Sprintf("import %s from '%s';\n", ident, spec)
	src = strings.Replace(src, importMarker, importLine+importMarker, 1)

	const insertMarker = "// scaffold:insert"
	idx := strings.Index(src, insertMarker)
	if idx < 0 {
		return fmt.Errorf("%s: missing %q marker", registryPath, insertMarker)
	}
	lineStart := strings.LastIndex(src[:idx], "\n") + 1
	indent := src[lineStart:idx]
	// src[:idx] already ends with the marker line's indentation; reuse it for
	// the inserted entry so the marker keeps its original indent too.
	src = src[:idx] + ident + ",\n" + indent + src[idx:]
	return os.WriteFile(registryPath, []byte(src), 0o644)
}
