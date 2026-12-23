package pluginapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validBaseManifest() Manifest {
	return Manifest{
		ID:          "demo",
		Name:        "Demo",
		Version:     "0.1.0",
		DependsOn:   []string{"system"},
		EngineRange: ">=1.0.0 <2.0.0",
		Components:  []string{"/demo/index"},
	}
}

func TestManifestDependencyValidation(t *testing.T) {
	ok := validBaseManifest()
	ok.DependsOn = []string{"system", "notice"}
	ok.DependsOnRepos = map[string]string{"notice": "acme/dragz-plugin-notice#plugins/notice"}
	ok.GoRequires = []string{"github.com/foo/bar@v1.2.3", "example.com/mod@v0.0.0-20240701034025-d67f41855da4"}
	ok.NpmDependencies = map[string]string{"dayjs": "^1.11.0", "@scope/pkg": ">=1.0.0 <2.0.0"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*Manifest)
		want   string
	}{
		{"goRequire without version", func(m *Manifest) { m.GoRequires = []string{"github.com/foo/bar"} }, "invalid goRequires entry"},
		{"goRequire non-semver", func(m *Manifest) { m.GoRequires = []string{"github.com/foo/bar@latest"} }, "goRequires"},
		{"goRequire bad module", func(m *Manifest) { m.GoRequires = []string{"-evil/mod@v1.0.0"} }, "invalid goRequires module"},
		{"goRequire duplicate", func(m *Manifest) {
			m.GoRequires = []string{"github.com/foo/bar@v1.0.0", "github.com/foo/bar@v1.2.0"}
		}, "more than once"},
		{"dependsOnRepos not in dependsOn", func(m *Manifest) {
			m.DependsOnRepos = map[string]string{"notice": "acme/notice"}
		}, "must also be listed in dependsOn"},
		{"dependsOnRepos bad repo", func(m *Manifest) {
			m.DependsOn = []string{"system", "notice"}
			m.DependsOnRepos = map[string]string{"notice": "https://gitlab.com/acme/notice"}
		}, "dependsOnRepos"},
		{"dependsOnRepos bad subdir", func(m *Manifest) {
			m.DependsOn = []string{"system", "notice"}
			m.DependsOnRepos = map[string]string{"notice": "acme/notice#../escape"}
		}, "invalid subdir"},
		{"npm bad package name", func(m *Manifest) {
			m.NpmDependencies = map[string]string{"Bad Name": "^1.0.0"}
		}, "invalid npmDependencies package"},
		{"npm empty version", func(m *Manifest) {
			m.NpmDependencies = map[string]string{"dayjs": "  "}
		}, "invalid npmDependencies version"},
		{"npm version flag injection", func(m *Manifest) {
			m.NpmDependencies = map[string]string{"dayjs": "--save"}
		}, "invalid npmDependencies version"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := validBaseManifest()
			tc.mutate(&m)
			err := m.Validate()
			if err == nil {
				t.Fatalf("want error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestMissingGoRequires(t *testing.T) {
	backend := t.TempDir()
	mustWrite(t, filepath.Join(backend, "go.mod"), `module dragz-admin/backend

go 1.26.0

require (
	github.com/foo/bar v1.2.3
	github.com/old/mod v0.9.0
)
`)
	missing, err := missingGoRequires(backend, []string{
		"github.com/foo/bar@v1.2.3",
		"github.com/old/mod@v1.0.0",
		"github.com/new/mod@v1.5.0",
	})
	if err != nil {
		t.Fatalf("missingGoRequires: %v", err)
	}
	if len(missing) != 2 {
		t.Fatalf("missing = %+v, want 2 entries", missing)
	}
	if missing[0].Path != "github.com/old/mod" || missing[1].Path != "github.com/new/mod" {
		t.Fatalf("unexpected missing order: %+v", missing)
	}
}

func TestEnsureGoRequires(t *testing.T) {
	backend := t.TempDir()
	goMod := filepath.Join(backend, "go.mod")
	mustWrite(t, goMod, "module dragz-admin/backend\n\ngo 1.26.0\n\nrequire (\n\tgithub.com/foo/bar v1.2.3\n)\n")

	// Without sync: error lists the module and the exact command.
	err := ensureGoRequires(t.Context(), backend, []string{"github.com/new/mod@v1.5.0"}, false)
	if err == nil || !strings.Contains(err.Error(), "github.com/new/mod@v1.5.0") || !strings.Contains(err.Error(), "-sync-deps") {
		t.Fatalf("want missing module error, got %v", err)
	}

	// With sync: run go get and update go.mod.
	oldRunner := depRunner
	t.Cleanup(func() { depRunner = oldRunner })
	var gotDir, gotBin string
	var gotArgs []string
	depRunner = func(_ context.Context, dir, bin string, args ...string) (string, error) {
		gotDir, gotBin, gotArgs = dir, bin, append([]string(nil), args...)
		content, _ := os.ReadFile(goMod)
		updated := strings.Replace(string(content), "\tgithub.com/foo/bar v1.2.3\n", "\tgithub.com/foo/bar v1.2.3\n\tgithub.com/new/mod v1.5.0\n", 1)
		if err := os.WriteFile(goMod, []byte(updated), 0o644); err != nil {
			t.Fatal(err)
		}
		return "go: added github.com/new/mod v1.5.0", nil
	}
	if err := ensureGoRequires(t.Context(), backend, []string{"github.com/new/mod@v1.5.0"}, true); err != nil {
		t.Fatalf("ensureGoRequires sync: %v", err)
	}
	if gotDir != backend || gotBin != "go" {
		t.Fatalf("runner called with dir=%q bin=%q", gotDir, gotBin)
	}
	if strings.Join(gotArgs, " ") != "get github.com/new/mod@v1.5.0" {
		t.Fatalf("runner args = %v", gotArgs)
	}
}

func TestEnsureNpmDependencies(t *testing.T) {
	repo := t.TempDir()
	adminDir := filepath.Join(repo, "frontend", "admin")
	pkgPath := filepath.Join(adminDir, "package.json")
	mustWrite(t, pkgPath, `{
  "name": "admin",
  "dependencies": {
    "antd": "^6.6.1",
    "dayjs": "^1.11.23"
  },
  "devDependencies": {
    "vitest": "^4.0.13"
  }
}
`)
	deps := map[string]string{"some-lib": "^2.1.0", "dayjs": "^1.11.0", "vitest": "^4.0.0"}

	// dayjs/vitest already present → only some-lib is missing.
	err := ensureNpmDependencies(t.Context(), repo, deps, false)
	if err == nil || !strings.Contains(err.Error(), "some-lib@^2.1.0") || strings.Contains(err.Error(), "dayjs@") {
		t.Fatalf("want only some-lib missing, got %v", err)
	}

	oldRunner := depRunner
	t.Cleanup(func() { depRunner = oldRunner })
	var gotDir, gotBin string
	depRunner = func(_ context.Context, dir, bin string, args ...string) (string, error) {
		gotDir, gotBin = dir, bin
		return "", nil
	}
	if err := ensureNpmDependencies(t.Context(), repo, deps, true); err != nil {
		t.Fatalf("ensureNpmDependencies sync: %v", err)
	}
	if gotDir != adminDir || gotBin != "npm" {
		t.Fatalf("runner called with dir=%q bin=%q", gotDir, gotBin)
	}
	raw, _ := os.ReadFile(pkgPath)
	var pkg npmPackageFile
	if err := json.Unmarshal(raw, &pkg); err != nil {
		t.Fatalf("package.json invalid after merge: %v\n%s", err, raw)
	}
	if pkg.Dependencies["some-lib"] != "^2.1.0" {
		t.Fatalf("some-lib not merged: %+v", pkg.Dependencies)
	}
	if pkg.Dependencies["antd"] != "^6.6.1" || pkg.DevDependencies["vitest"] != "^4.0.13" {
		t.Fatalf("existing entries changed: %s", raw)
	}
}

func TestMergePackageDependenciesEmptyBlock(t *testing.T) {
	pkgPath := filepath.Join(t.TempDir(), "package.json")
	mustWrite(t, pkgPath, `{
  "name": "admin",
  "dependencies": {}
}
`)
	if err := mergePackageDependencies(pkgPath, map[string]string{"b-pkg": "^1.0.0", "a-pkg": "^2.0.0"}); err != nil {
		t.Fatalf("merge: %v", err)
	}
	raw, _ := os.ReadFile(pkgPath)
	var pkg npmPackageFile
	if err := json.Unmarshal(raw, &pkg); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	if pkg.Dependencies["a-pkg"] != "^2.0.0" || pkg.Dependencies["b-pkg"] != "^1.0.0" {
		t.Fatalf("deps = %+v", pkg.Dependencies)
	}
	if !strings.Contains(string(raw), `"a-pkg": "^2.0.0"`) {
		t.Fatalf("unexpected formatting:\n%s", raw)
	}
}

func TestAssembleRejectsNestedModuleFiles(t *testing.T) {
	zipBody := buildRepoZip(t, "demo-main", map[string]string{
		"manifest.json": `{
  "id": "demo", "name": "Demo", "version": "0.1.0",
  "engineRange": ">=1.0.0 <2.0.0", "components": ["/demo/index"]
}
`,
		"backend/go.mod":                "module demo\n",
		"backend/plugin.go":             "package demo\n",
		"frontend/pages/demo/index.tsx": "export function DemoPage() { return null }\n",
	})
	serveRepoZip(t, zipBody)
	host := newCleanHost(t)
	_, err := Assemble(AssembleOptions{Host: host.Host, Repo: "acme/demo"})
	if err == nil || !strings.Contains(err.Error(), "backend/go.mod is not allowed") || !strings.Contains(err.Error(), "goRequires") {
		t.Fatalf("want nested go.mod rejection, got %v", err)
	}

	// Pack must reject the same layout in the host tree.
	host2 := newPluginHost(t)
	mustWrite(t, filepath.Join(host2.Host.BackendRoot, "plugins", "demo", "go.mod"), "module demo\n")
	if _, err := Pack(PackOptions{Host: host2.Host, PluginID: "demo", OutputDir: filepath.Join(t.TempDir(), "out")}); err == nil || !strings.Contains(err.Error(), "go.mod is not allowed") {
		t.Fatalf("want pack rejection, got %v", err)
	}
}

func TestAssembleMissingThirdPartyDeps(t *testing.T) {
	manifest := `{
  "id": "demo", "name": "Demo", "version": "0.1.0",
  "engineRange": ">=1.0.0 <2.0.0", "components": ["/demo/index"],
  "goRequires": ["github.com/new/mod@v1.5.0"],
  "npmDependencies": {"some-lib": "^2.1.0"}
}
`
	zipBody := buildRepoZip(t, "demo-main", map[string]string{
		"manifest.json":                 manifest,
		"backend/plugin.go":             "package demo\n",
		"frontend/pages/demo/index.tsx": "export function DemoPage() { return null }\n",
	})
	serveRepoZip(t, zipBody)
	host := newCleanHost(t)
	mustWrite(t, filepath.Join(host.Host.BackendRoot, "go.mod"), "module dragz-admin/backend\n\ngo 1.26.0\n")
	mustWrite(t, filepath.Join(host.Host.RepoRoot, "frontend", "admin", "package.json"), `{
  "name": "admin",
  "dependencies": {}
}
`)

	// Missing Go module fails before the plugin is copied.
	_, err := Assemble(AssembleOptions{Host: host.Host, Repo: "acme/demo"})
	if err == nil || !strings.Contains(err.Error(), "github.com/new/mod@v1.5.0") {
		t.Fatalf("want missing Go module error, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(host.Host.BackendRoot, "plugins", "demo")); !os.IsNotExist(statErr) {
		t.Fatalf("plugin must not be copied on dependency failure, stat err=%v", statErr)
	}

	// Satisfy Go, then hit the missing npm package.
	mustWrite(t, filepath.Join(host.Host.BackendRoot, "go.mod"), "module dragz-admin/backend\n\ngo 1.26.0\n\nrequire (\n\tgithub.com/new/mod v1.5.0\n)\n")
	_, err = Assemble(AssembleOptions{Host: host.Host, Repo: "acme/demo"})
	if err == nil || !strings.Contains(err.Error(), "some-lib@^2.1.0") || !strings.Contains(err.Error(), "npm install") {
		t.Fatalf("want missing npm package error, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(host.Host.BackendRoot, "plugins", "demo")); !os.IsNotExist(statErr) {
		t.Fatalf("plugin must not be copied on npm dependency failure, stat err=%v", statErr)
	}

	// With SyncDeps the npm dependency is merged and npm install is invoked.
	oldRunner := depRunner
	t.Cleanup(func() { depRunner = oldRunner })
	calls := 0
	depRunner = func(_ context.Context, dir, bin string, args ...string) (string, error) {
		calls++
		if bin != "npm" || strings.Join(args, " ") != "install" {
			t.Fatalf("unexpected runner call: %s %v", bin, args)
		}
		return "", nil
	}
	if _, err := Assemble(AssembleOptions{Host: host.Host, Repo: "acme/demo", SyncDeps: true}); err != nil {
		t.Fatalf("assemble with sync-deps: %v", err)
	}
	if calls != 1 {
		t.Fatalf("npm install calls = %d, want 1", calls)
	}
	pkgRaw, _ := os.ReadFile(filepath.Join(host.Host.RepoRoot, "frontend", "admin", "package.json"))
	if !strings.Contains(string(pkgRaw), `"some-lib": "^2.1.0"`) {
		t.Fatalf("npm dependency not merged:\n%s", pkgRaw)
	}
	if _, err := os.Stat(filepath.Join(host.Host.BackendRoot, "plugins", "demo", "plugin.go")); err != nil {
		t.Fatalf("plugin not installed: %v", err)
	}
}

func TestAssembleWithDeps(t *testing.T) {
	rootZip := buildRepoZip(t, "root-plugin-main", map[string]string{
		"manifest.json": `{
  "id": "root", "name": "Root", "version": "0.1.0",
  "dependsOn": ["system", "dep"],
  "dependsOnRepos": {"dep": "acme/dep-plugin"},
  "engineRange": ">=1.0.0 <2.0.0", "components": ["/root/index"]
}
`,
		"backend/plugin.go":             "package root\n",
		"frontend/pages/root/index.tsx": "export function RootPage() { return null }\n",
		"frontend/locales/en.json":      `{"pages":{"root":{"title":"Root"}}}` + "\n",
	})
	depZip := buildRepoZip(t, "dep-plugin-main", map[string]string{
		"manifest.json": `{
  "id": "dep", "name": "Dep", "version": "0.1.0",
  "dependsOn": ["system"],
  "engineRange": ">=1.0.0 <2.0.0", "components": ["/dep/index"]
}
`,
		"backend/plugin.go":            "package dep\n",
		"frontend/pages/dep/index.tsx": "export function DepPage() { return null }\n",
		"frontend/locales/en.json":     `{"pages":{"dep":{"title":"Dep"}}}` + "\n",
	})
	serveRepoMap(t, map[string][]byte{
		"/acme/root-plugin/archive/HEAD.zip": rootZip,
		"/acme/dep-plugin/archive/HEAD.zip":  depZip,
	})

	host := newCleanHost(t)
	// Without WithDeps: clear error pointing at -with-deps, nothing installed.
	_, err := Assemble(AssembleOptions{Host: host.Host, Repo: "acme/root-plugin"})
	if err == nil || !strings.Contains(err.Error(), "-with-deps") || !strings.Contains(err.Error(), "dep") {
		t.Fatalf("want with-deps hint, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(host.Host.BackendRoot, "plugins", "root")); !os.IsNotExist(statErr) {
		t.Fatalf("root must not be installed without its dependency")
	}

	res, err := Assemble(AssembleOptions{Host: host.Host, Repo: "acme/root-plugin", WithDeps: true})
	if err != nil {
		t.Fatalf("assemble with deps: %v", err)
	}
	if res.Manifest.ID != "root" {
		t.Fatalf("manifest id = %q", res.Manifest.ID)
	}
	if strings.Join(res.InstalledDeps, ",") != "dep" {
		t.Fatalf("InstalledDeps = %v, want [dep]", res.InstalledDeps)
	}
	for _, id := range []string{"dep", "root"} {
		if _, err := os.Stat(filepath.Join(host.Host.BackendRoot, "plugins", id, "plugin.go")); err != nil {
			t.Fatalf("plugins/%s missing: %v", id, err)
		}
	}
	allGo, _ := os.ReadFile(filepath.Join(host.Host.BackendRoot, "plugins", "all", "all.go"))
	if !strings.Contains(string(allGo), "dep.Plugin{}") || !strings.Contains(string(allGo), "root.Plugin{}") {
		t.Fatalf("all.go missing registrations:\n%s", allGo)
	}
	pm, _ := os.ReadFile(filepath.Join(host.Host.RepoRoot, "frontend", "admin", "src", "router", "page-map.tsx"))
	if !strings.Contains(string(pm), "'/dep/index'") || !strings.Contains(string(pm), "'/root/index'") {
		t.Fatalf("page-map missing entries:\n%s", pm)
	}
}

func TestAssembleWithDepsSubdirAndCycle(t *testing.T) {
	monoZip := buildRepoZip(t, "mono-main", map[string]string{
		"plugins/dep/manifest.json": `{
  "id": "dep", "name": "Dep", "version": "0.1.0",
  "dependsOn": ["system"],
  "engineRange": ">=1.0.0 <2.0.0", "components": ["/dep/index"]
}
`,
		"plugins/dep/backend/plugin.go":            "package dep\n",
		"plugins/dep/frontend/pages/dep/index.tsx": "export function DepPage() { return null }\n",
	})
	rootZip := buildRepoZip(t, "root-main", map[string]string{
		"manifest.json": `{
  "id": "root", "name": "Root", "version": "0.1.0",
  "dependsOn": ["system", "dep"],
  "dependsOnRepos": {"dep": "acme/mono#plugins/dep"},
  "engineRange": ">=1.0.0 <2.0.0", "components": ["/root/index"]
}
`,
		"backend/plugin.go":             "package root\n",
		"frontend/pages/root/index.tsx": "export function RootPage() { return null }\n",
	})
	serveRepoMap(t, map[string][]byte{
		"/acme/root/archive/HEAD.zip": rootZip,
		"/acme/mono/archive/HEAD.zip": monoZip,
	})
	host := newCleanHost(t)
	if _, err := Assemble(AssembleOptions{Host: host.Host, Repo: "acme/root", WithDeps: true}); err != nil {
		t.Fatalf("assemble with subdir dependency: %v", err)
	}
	if _, err := os.Stat(filepath.Join(host.Host.BackendRoot, "plugins", "dep", "plugin.go")); err != nil {
		t.Fatalf("subdir dependency not installed: %v", err)
	}

	// Cycle: a → b → a must fail cleanly.
	cycA := buildRepoZip(t, "a-main", map[string]string{
		"manifest.json": `{
  "id": "cyca", "name": "A", "version": "0.1.0",
  "dependsOn": ["cycb"], "dependsOnRepos": {"cycb": "acme/cycb"},
  "engineRange": ">=1.0.0 <2.0.0", "components": ["/cyca/index"]
}
`,
		"backend/plugin.go": "package cyca\n",
	})
	cycB := buildRepoZip(t, "b-main", map[string]string{
		"manifest.json": `{
  "id": "cycb", "name": "B", "version": "0.1.0",
  "dependsOn": ["cyca"], "dependsOnRepos": {"cyca": "acme/cyca"},
  "engineRange": ">=1.0.0 <2.0.0", "components": ["/cycb/index"]
}
`,
		"backend/plugin.go": "package cycb\n",
	})
	serveRepoMap(t, map[string][]byte{
		"/acme/cyca/archive/HEAD.zip": cycA,
		"/acme/cycb/archive/HEAD.zip": cycB,
	})
	host2 := newCleanHost(t)
	_, err := Assemble(AssembleOptions{Host: host2.Host, Repo: "acme/cyca", WithDeps: true})
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("want dependency cycle error, got %v", err)
	}
}

func serveRepoZip(t *testing.T, body []byte) {
	t.Helper()
	serveRepoMap(t, map[string][]byte{
		"/acme/demo/archive/HEAD.zip": body,
	})
}

func serveRepoMap(t *testing.T, archives map[string][]byte) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := archives[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	oldWeb, oldAPI := githubWebBase, githubAPIBase
	githubWebBase, githubAPIBase = srv.URL, srv.URL
	t.Cleanup(func() { githubWebBase, githubAPIBase = oldWeb, oldAPI })
}
