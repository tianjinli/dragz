package pluginapi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanPageMapEntriesCollectsMultipleEntriesInOneDir(t *testing.T) {
	dir := t.TempDir()
	pageMap := filepath.Join(dir, "page-map.tsx")
	mustWrite(t, pageMap, `export const pageMap: PageMap = {
  '/system/notice/index': named(() => import('@/pages/system/notice'), 'NoticePage'),
  '/system/message/index': named(() => import('@/pages/system/notice/my-messages'), 'MyMessagesPage'),
  '/system/user/index': named(() => import('@/pages/system/user'), 'UserPage'),
};
`)

	entries, err := scanPageMapEntries(pageMap, []string{"system/notice"})
	if err != nil {
		t.Fatalf("scanPageMapEntries: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(entries), entries)
	}
	if entries[0].Component != "/system/notice/index" || entries[0].Module != "system/notice" || entries[0].Export != "NoticePage" {
		t.Fatalf("entry[0] = %+v", entries[0])
	}
	if entries[1].Component != "/system/message/index" || entries[1].Module != "system/notice/my-messages" || entries[1].Export != "MyMessagesPage" {
		t.Fatalf("entry[1] = %+v", entries[1])
	}
}

func TestScanPageMapEntriesMissingFileIsNotAnError(t *testing.T) {
	entries, err := scanPageMapEntries(filepath.Join(t.TempDir(), "missing.tsx"), []string{"demo"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("got %d entries, want 0", len(entries))
	}
}

func TestLoadPageMapEntriesPrefersRecordedThenFallsBack(t *testing.T) {
	pkg := t.TempDir()
	mustWrite(t, filepath.Join(pkg, FrontendPageMapFile), `[
  {"component": "/demo/index", "module": "demo", "export": "DemoPage"},
  {"component": "/demo/extra", "module": "demo/extra", "export": "DemoExtraPage"}
]`)

	manifest := Manifest{ID: "demo", Components: []string{"/demo/index", "/demo/other"}}
	entries, err := loadPageMapEntries(pkg, manifest)
	if err != nil {
		t.Fatalf("loadPageMapEntries: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3: %+v", len(entries), entries)
	}
	if entries[0].Component != "/demo/index" || entries[1].Component != "/demo/extra" {
		t.Fatalf("recorded entries not preserved: %+v", entries)
	}
	if entries[2].Component != "/demo/other" || entries[2].Module != "demo/other" || entries[2].Export != "DemoPage" {
		t.Fatalf("fallback entry = %+v", entries[2])
	}
}

func TestLoadPageMapEntriesWithoutRecordingFallsBackToManifest(t *testing.T) {
	pkg := t.TempDir()
	manifest := Manifest{ID: "demo", Components: []string{"/demo/index"}}
	entries, err := loadPageMapEntries(pkg, manifest)
	if err != nil {
		t.Fatalf("loadPageMapEntries: %v", err)
	}
	if len(entries) != 1 || entries[0].Component != "/demo/index" || entries[0].Module != "demo" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestPatchPluginUIIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	registry := filepath.Join(dir, "registry.tsx")
	mustWrite(t, registry, `import type { ComponentType } from 'react';
// scaffold:imports

export const pluginUI: PluginUI[] = [
  // scaffold:insert
];
`)

	if err := PatchPluginUI(registry, "notice", "system/notice"); err != nil {
		t.Fatalf("first patch: %v", err)
	}
	first, _ := os.ReadFile(registry)
	if !strings.Contains(string(first), "import noticePluginUI from '@/pages/system/notice/plugin-ui';") {
		t.Fatalf("import not inserted: %s", first)
	}
	if !strings.Contains(string(first), "  noticePluginUI,\n") {
		t.Fatalf("registry entry not inserted: %s", first)
	}

	if err := PatchPluginUI(registry, "notice", "system/notice"); err != nil {
		t.Fatalf("second patch: %v", err)
	}
	second, _ := os.ReadFile(registry)
	if string(first) != string(second) {
		t.Fatalf("second patch changed file:\n%s\n---\n%s", first, second)
	}
}

func TestPatchPluginUIRequiresMarkers(t *testing.T) {
	dir := t.TempDir()
	registry := filepath.Join(dir, "registry.tsx")
	mustWrite(t, registry, "export const pluginUI = [];\n")
	if err := PatchPluginUI(registry, "notice", "system/notice"); err == nil {
		t.Fatal("expected error for missing markers")
	}
}

func TestPatchPageMapUpdatesSpacedComponentList(t *testing.T) {
	dir := t.TempDir()
	pageMap := filepath.Join(dir, "page-map.tsx")
	testFile := filepath.Join(dir, "page-map.test.tsx")
	mustWrite(t, pageMap, `export const pageMap = {
  '/profile/index': named(() => import('@/pages/profile'), 'ProfilePage'),
};
`)
	mustWrite(t, testFile, `const backendComponents = [
  '/system/user/index',
];

describe('x', () => {});
`)

	if err := PatchPageMap(pageMap, testFile, "/demo/index", "demo", "DemoPage"); err != nil {
		t.Fatalf("PatchPageMap: %v", err)
	}
	pm, _ := os.ReadFile(pageMap)
	if !strings.Contains(string(pm), "'/demo/index': named(() => import('@/pages/demo'), 'DemoPage')") {
		t.Fatalf("page-map not patched: %s", pm)
	}
	tc, _ := os.ReadFile(testFile)
	if !strings.Contains(string(tc), "const backendComponents = [\n  '/system/user/index',\n  '/demo/index',\n];") {
		t.Fatalf("test list not patched: %s", tc)
	}
}
