package pluginapi

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRepoRef(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		ref     string
		want    RepoRef
		wantErr bool
	}{
		{name: "shorthand", raw: "acme/dragz-plugin-demo", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo"}},
		{name: "shorthand with ref", raw: "acme/dragz-plugin-demo", ref: "v0.1.0", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo", Ref: "v0.1.0"}},
		{name: "https url", raw: "https://github.com/acme/dragz-plugin-demo", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo"}},
		{name: "https url .git", raw: "https://github.com/acme/dragz-plugin-demo.git", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo"}},
		{name: "https url trailing slash", raw: "https://github.com/acme/dragz-plugin-demo/", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo"}},
		{name: "host without scheme", raw: "github.com/acme/dragz-plugin-demo", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo"}},
		{name: "ssh url", raw: "git@github.com:acme/dragz-plugin-demo.git", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo"}},
		{name: "tree ref in url", raw: "https://github.com/acme/dragz-plugin-demo/tree/v1.2.3", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo", Ref: "v1.2.3"}},
		{name: "tree ref with slash", raw: "https://github.com/acme/dragz-plugin-demo/tree/release/v1", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo", Ref: "release/v1"}},
		{name: "release tag in url", raw: "https://github.com/acme/dragz-plugin-demo/releases/tag/v0.2.0", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo", Ref: "v0.2.0"}},
		{name: "flag ref agrees with url", raw: "https://github.com/acme/dragz-plugin-demo/tree/main", ref: "main", want: RepoRef{Owner: "acme", Repo: "dragz-plugin-demo", Ref: "main"}},
		{name: "flag ref conflicts with url", raw: "https://github.com/acme/dragz-plugin-demo/tree/main", ref: "dev", wantErr: true},
		{name: "non github host", raw: "https://gitlab.com/acme/dragz-plugin-demo", wantErr: true},
		{name: "missing repo", raw: "https://github.com/acme", wantErr: true},
		{name: "unexpected path", raw: "https://github.com/acme/dragz-plugin-demo/blob/main/README.md", wantErr: true},
		{name: "empty", raw: "  ", wantErr: true},
		{name: "bad ref traversal", raw: "acme/dragz-plugin-demo", ref: "../main", wantErr: true},
		{name: "bad ref space", raw: "acme/dragz-plugin-demo", ref: "my branch", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseRepoRef(tc.raw, tc.ref)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseRepoRef(%q, %q) = %+v, want error", tc.raw, tc.ref, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseRepoRef(%q, %q): %v", tc.raw, tc.ref, err)
			}
			if got != tc.want {
				t.Fatalf("ParseRepoRef(%q, %q) = %+v, want %+v", tc.raw, tc.ref, got, tc.want)
			}
		})
	}
}

func TestRepoArchiveURL(t *testing.T) {
	ref := RepoRef{Owner: "acme", Repo: "dragz-plugin-demo"}
	if got, want := ref.ArchiveURL(""), "https://github.com/acme/dragz-plugin-demo/archive/HEAD.zip"; got != want {
		t.Fatalf("public url = %q, want %q", got, want)
	}
	ref.Ref = "release/v1"
	if got, want := ref.ArchiveURL(""), "https://github.com/acme/dragz-plugin-demo/archive/release/v1.zip"; got != want {
		t.Fatalf("public ref url = %q, want %q", got, want)
	}
	if got, want := ref.ArchiveURL("tok"), "https://api.github.com/repos/acme/dragz-plugin-demo/zipball/release/v1"; got != want {
		t.Fatalf("token url = %q, want %q", got, want)
	}
}

func TestDownloadRepoArchive(t *testing.T) {
	var gotPath, gotAuth, gotAccept string
	zipBody := buildZip(t, "repo-main/manifest.json", "{}")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(zipBody)
	}))
	defer srv.Close()
	oldWeb, oldAPI := githubWebBase, githubAPIBase
	githubWebBase, githubAPIBase = srv.URL, srv.URL
	t.Cleanup(func() { githubWebBase, githubAPIBase = oldWeb, oldAPI })

	ref := RepoRef{Owner: "acme", Repo: "dragz-plugin-demo", Ref: "main"}
	dest := filepath.Join(t.TempDir(), "src.zip")
	if err := DownloadRepoArchive(t.Context(), ref, "", dest); err != nil {
		t.Fatalf("download: %v", err)
	}
	if gotPath != "/acme/dragz-plugin-demo/archive/main.zip" {
		t.Fatalf("public path = %q", gotPath)
	}
	if gotAuth != "" {
		t.Fatalf("unexpected auth header: %q", gotAuth)
	}
	if b, err := os.ReadFile(dest); err != nil || !bytes.Equal(b, zipBody) {
		t.Fatalf("saved archive mismatch: %v", err)
	}

	if err := DownloadRepoArchive(t.Context(), ref, "secret", dest); err != nil {
		t.Fatalf("download with token: %v", err)
	}
	if gotPath != "/repos/acme/dragz-plugin-demo/zipball/main" {
		t.Fatalf("api path = %q", gotPath)
	}
	if gotAuth != "Bearer secret" {
		t.Fatalf("auth header = %q", gotAuth)
	}
	if gotAccept != "application/vnd.github+json" {
		t.Fatalf("accept header = %q", gotAccept)
	}
}

func TestDownloadRepoArchiveError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Not Found", http.StatusNotFound)
	}))
	defer srv.Close()
	oldWeb, oldAPI := githubWebBase, githubAPIBase
	githubWebBase, githubAPIBase = srv.URL, srv.URL
	t.Cleanup(func() { githubWebBase, githubAPIBase = oldWeb, oldAPI })

	err := DownloadRepoArchive(t.Context(), RepoRef{Owner: "acme", Repo: "missing"}, "", filepath.Join(t.TempDir(), "x.zip"))
	if err == nil {
		t.Fatal("want error for 404")
	}
	if !strings.Contains(err.Error(), "HTTP 404") || !strings.Contains(err.Error(), "GITHUB_TOKEN") {
		t.Fatalf("error missing status/token hint: %v", err)
	}
}

func TestAssembleFromRepo(t *testing.T) {
	zipBody := buildRepoZip(t, "dragz-plugin-demo-main", map[string]string{
		"manifest.json": `{
  "id": "demo",
  "name": "Demo",
  "version": "0.1.0",
  "dependsOn": ["system"],
  "engineRange": ">=1.0.0 <2.0.0",
  "components": ["/demo/index"]
}
`,
		"backend/plugin.go":             "package demo\n",
		"backend/plugin_test.go":        "package demo\n", // must not be copied
		"frontend/pages/demo/index.tsx": "export function DemoPage() { return null }\n",
		"frontend/locales/en.json":      `{"pages":{"demo":{"title":"Demo"}}}` + "\n",
		"frontend/locales/zh.json":      `{"pages":{"demo":{"title":"演示"}}}` + "\n",
	})
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write(zipBody)
	}))
	defer srv.Close()
	oldWeb, oldAPI := githubWebBase, githubAPIBase
	githubWebBase, githubAPIBase = srv.URL, srv.URL
	t.Cleanup(func() { githubWebBase, githubAPIBase = oldWeb, oldAPI })

	host := newCleanHost(t)
	res, err := Assemble(AssembleOptions{
		Host: host.Host,
		Repo: "https://github.com/acme/dragz-plugin-demo",
		Ref:  "main",
	})
	if err != nil {
		t.Fatalf("assemble from repo: %v", err)
	}
	if gotPath != "/acme/dragz-plugin-demo/archive/main.zip" {
		t.Fatalf("download path = %q", gotPath)
	}
	if res.Manifest.ID != "demo" {
		t.Fatalf("manifest id = %q", res.Manifest.ID)
	}
	if _, err := os.Stat(filepath.Join(host.Host.BackendRoot, "plugins", "demo", "plugin.go")); err != nil {
		t.Fatalf("plugin.go: %v", err)
	}
	if _, err := os.Stat(filepath.Join(host.Host.BackendRoot, "plugins", "demo", "plugin_test.go")); !os.IsNotExist(err) {
		t.Fatalf("plugin_test.go should be skipped, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(host.Host.RepoRoot, "frontend", "admin", "src", "pages", "demo", "index.tsx")); err != nil {
		t.Fatalf("page: %v", err)
	}
	allGo, _ := os.ReadFile(filepath.Join(host.Host.BackendRoot, "plugins", "all", "all.go"))
	if !strings.Contains(string(allGo), "demo.Plugin{}") {
		t.Fatalf("all.go not patched: %s", allGo)
	}
	pm, _ := os.ReadFile(filepath.Join(host.Host.RepoRoot, "frontend", "admin", "src", "router", "page-map.tsx"))
	if !strings.Contains(string(pm), "'/demo/index'") {
		t.Fatalf("page-map not patched: %s", pm)
	}
}

func TestAssembleFromRepoSubdir(t *testing.T) {
	zipBody := buildRepoZip(t, "dragz-plugins-main", map[string]string{
		"README.md": "# plugins monorepo\n",
		"plugins/demo/manifest.json": `{
  "id": "demo",
  "name": "Demo",
  "version": "0.1.0",
  "engineRange": ">=1.0.0 <2.0.0",
  "components": ["/demo/index"]
}
`,
		"plugins/demo/backend/plugin.go":             "package demo\n",
		"plugins/demo/frontend/pages/demo/index.tsx": "export function DemoPage() { return null }\n",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(zipBody)
	}))
	defer srv.Close()
	oldWeb, oldAPI := githubWebBase, githubAPIBase
	githubWebBase, githubAPIBase = srv.URL, srv.URL
	t.Cleanup(func() { githubWebBase, githubAPIBase = oldWeb, oldAPI })

	host := newCleanHost(t)
	res, err := Assemble(AssembleOptions{
		Host:   host.Host,
		Repo:   "acme/dragz-plugins",
		Subdir: "plugins/demo",
	})
	if err != nil {
		t.Fatalf("assemble subdir: %v", err)
	}
	if res.Manifest.ID != "demo" {
		t.Fatalf("manifest id = %q", res.Manifest.ID)
	}
	if _, err := os.Stat(filepath.Join(host.Host.BackendRoot, "plugins", "demo", "plugin.go")); err != nil {
		t.Fatalf("plugin.go: %v", err)
	}

	// A missing subdir must fail with a clear message.
	_, err = Assemble(AssembleOptions{
		Host:   host.Host,
		Repo:   "acme/dragz-plugins",
		Subdir: "plugins/nope",
		Force:  true,
	})
	if err == nil || !strings.Contains(err.Error(), "manifest.json missing") {
		t.Fatalf("want manifest missing error, got %v", err)
	}
}

func TestAssembleSourceValidation(t *testing.T) {
	host := newCleanHost(t)
	if _, err := Assemble(AssembleOptions{Host: host.Host}); err == nil {
		t.Fatal("want error when neither zip nor repo is given")
	}
	if _, err := Assemble(AssembleOptions{Host: host.Host, ZipPath: "a.zip", Repo: "acme/demo"}); err == nil {
		t.Fatal("want error when both zip and repo are given")
	}
	if _, err := Assemble(AssembleOptions{Host: host.Host, Repo: "acme/demo", Subdir: "../escape"}); err == nil {
		t.Fatal("want error for unsafe subdir")
	}
}

func TestPackRepoLayoutRoundTrip(t *testing.T) {
	src := newPluginHost(t)
	dir := filepath.Join(t.TempDir(), "repo")
	out, err := Pack(PackOptions{Host: src.Host, PluginID: "demo", OutputDir: dir})
	if err != nil {
		t.Fatalf("pack to dir: %v", err)
	}
	if out != dir {
		t.Fatalf("output dir = %q, want %q", out, dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		t.Fatalf("manifest at repo root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "backend", "plugin.go")); err != nil {
		t.Fatalf("backend dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "frontend", "pages", "demo", "index.tsx")); err != nil {
		t.Fatalf("frontend pages: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "frontend", "locales", "en.json")); err != nil {
		t.Fatalf("locale fragment: %v", err)
	}
	// Non-empty output dir is rejected.
	if _, err := Pack(PackOptions{Host: src.Host, PluginID: "demo", OutputDir: dir}); err == nil {
		t.Fatal("want error for non-empty output dir")
	}

	// Simulate pushing the directory to GitHub: archive with a single top dir.
	entries := map[string]string{}
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		entries[filepath.ToSlash(rel)] = string(body)
		return nil
	})
	if err != nil {
		t.Fatalf("walk packed dir: %v", err)
	}
	zipBody := buildRepoZip(t, "dragz-plugin-demo-main", entries)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(zipBody)
	}))
	defer srv.Close()
	oldWeb, oldAPI := githubWebBase, githubAPIBase
	githubWebBase, githubAPIBase = srv.URL, srv.URL
	t.Cleanup(func() { githubWebBase, githubAPIBase = oldWeb, oldAPI })

	dst := newCleanHost(t)
	if _, err := Assemble(AssembleOptions{Host: dst.Host, Repo: "acme/dragz-plugin-demo"}); err != nil {
		t.Fatalf("assemble from packed repo layout: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst.Host.BackendRoot, "plugins", "demo", "plugin.go")); err != nil {
		t.Fatalf("plugin.go: %v", err)
	}
	en, _ := os.ReadFile(filepath.Join(dst.Host.RepoRoot, "frontend", "admin", "src", "locales", "en.json"))
	if !strings.Contains(string(en), `"demo"`) || !strings.Contains(string(en), "hello") {
		t.Fatalf("en locale missing demo: %s", en)
	}
}

// --- helpers ---------------------------------------------------------------

type testHost struct {
	Host HostPaths
}

// newPluginHost builds a host tree containing an assembled "demo" plugin.
func newPluginHost(t *testing.T) testHost {
	t.Helper()
	repo := t.TempDir()
	backend := filepath.Join(repo, "backend")
	pluginDir := filepath.Join(backend, "plugins", "demo")
	mustMkdir(t, pluginDir)
	mustMkdir(t, filepath.Join(backend, "plugins", "all"))
	mustMkdir(t, filepath.Join(backend, "plugins", "system"))
	mustWrite(t, filepath.Join(backend, "plugins", "system", "plugin.go"), "package system\n")
	mustWrite(t, filepath.Join(backend, "plugins", "all", "all.go"), cleanAllGo)
	mustWrite(t, filepath.Join(pluginDir, "plugin.go"), "package demo\n")
	mustWrite(t, filepath.Join(pluginDir, ManifestFileName), `{
  "id": "demo",
  "name": "Demo",
  "version": "0.1.0",
  "dependsOn": ["system"],
  "engineRange": ">=1.0.0 <2.0.0",
  "components": ["/demo/index"]
}
`)
	pageDir := filepath.Join(repo, "frontend", "admin", "src", "pages", "demo")
	mustMkdir(t, pageDir)
	mustWrite(t, filepath.Join(pageDir, "index.tsx"), "export function DemoPage() { return null }\n")
	routerDir := filepath.Join(repo, "frontend", "admin", "src", "router")
	mustMkdir(t, routerDir)
	mustWrite(t, filepath.Join(routerDir, "page-map.tsx"), "export const pageMap = {\n  '/profile/index': null,\n};\n")
	mustWrite(t, filepath.Join(routerDir, "page-map.test.tsx"), "const backendComponents=['/system/user/index'];\n")
	locDir := filepath.Join(repo, "frontend", "admin", "src", "locales")
	mustMkdir(t, locDir)
	mustWrite(t, filepath.Join(locDir, "en.json"), `{
  "pages": {
    "demo": {
      "title": "Demo",
      "intro": "hello"
    }
  }
}
`)
	mustWrite(t, filepath.Join(locDir, "zh.json"), `{
  "pages": {
    "demo": {
      "title": "演示",
      "intro": "你好"
    }
  }
}
`)
	return testHost{Host: HostPaths{RepoRoot: repo, BackendRoot: backend}}
}

// newCleanHost builds a host tree with no demo plugin installed.
func newCleanHost(t *testing.T) testHost {
	t.Helper()
	repo := t.TempDir()
	backend := filepath.Join(repo, "backend")
	mustMkdir(t, filepath.Join(backend, "plugins", "all"))
	mustMkdir(t, filepath.Join(backend, "plugins", "system"))
	mustWrite(t, filepath.Join(backend, "plugins", "system", "plugin.go"), "package system\n")
	mustWrite(t, filepath.Join(backend, "plugins", "all", "all.go"), cleanAllGo)
	mustMkdir(t, filepath.Join(repo, "frontend", "admin", "src", "pages"))
	routerDir := filepath.Join(repo, "frontend", "admin", "src", "router")
	mustMkdir(t, routerDir)
	mustWrite(t, filepath.Join(routerDir, "page-map.tsx"), "export const pageMap = {\n  '/profile/index': null,\n};\n")
	mustWrite(t, filepath.Join(routerDir, "page-map.test.tsx"), "const backendComponents=['/system/user/index'];\n")
	locDir := filepath.Join(repo, "frontend", "admin", "src", "locales")
	mustMkdir(t, locDir)
	mustWrite(t, filepath.Join(locDir, "en.json"), `{
  "pages": {
    "legacy": {
      "title": "Legacy"
    }
  }
}
`)
	mustWrite(t, filepath.Join(locDir, "zh.json"), `{
  "pages": {
    "legacy": {
      "title": "遗留"
    }
  }
}
`)
	return testHost{Host: HostPaths{RepoRoot: repo, BackendRoot: backend}}
}

const cleanAllGo = `package all

import (
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/plugins/system"
)

func All() []plugin.Plugin {
	return []plugin.Plugin{
		system.Plugin{},
		// scaffold:insert
	}
}
`

// buildZip zips alternating path/body pairs (paths already include the top dir).
func buildZip(t *testing.T, pairs ...string) []byte {
	t.Helper()
	if len(pairs)%2 != 0 {
		t.Fatal("buildZip: need path/body pairs")
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < len(pairs); i += 2 {
		w, err := zw.Create(pairs[i])
		if err != nil {
			t.Fatalf("zip create %s: %v", pairs[i], err)
		}
		if _, err := io.WriteString(w, pairs[i+1]); err != nil {
			t.Fatalf("zip write %s: %v", pairs[i], err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

// buildRepoZip builds a GitHub-archive-shaped zip with a single top-level dir.
func buildRepoZip(t *testing.T, topDir string, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(topDir + "/" + name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}
