package pluginapi

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// AssembleOptions controls Assemble. Provide either ZipPath (a local delivery
// zip) or Repo (a GitHub repository holding the package layout directly:
// manifest.json, backend/, frontend/).
type AssembleOptions struct {
	Host      HostPaths
	ZipPath   string
	Repo      string // GitHub repository URL or owner/repo, alternative to ZipPath
	Ref       string // branch/tag/commit for Repo (default: repository default branch)
	Subdir    string // subdirectory inside the repo/zip holding manifest.json (monorepos)
	Token     string // GitHub token for private repositories
	Force     bool   // overwrite existing plugins/<id> and frontend pages
	SkipPatch bool   // for tests: copy files only
	// SyncDeps installs missing Go/npm dependencies declared in manifest.json
	// (runs go get / npm install). Without it a missing dependency is an error.
	SyncDeps bool
	// WithDeps fetches dependency plugins declared in manifest.json
	// dependsOnRepos when they are not installed yet.
	WithDeps bool
}

// AssembleResult summarizes what was written into the host tree.
type AssembleResult struct {
	Manifest      Manifest
	PluginDir     string
	InstalledDeps []string // dependency plugin ids installed via dependsOnRepos
}

type assembleState struct {
	visiting  map[string]bool
	installed map[string]bool
}

// Assemble unpacks a delivery zip (or a GitHub repository archive) into the
// host monorepo: backend/plugins/<id>, plugins/all registration, frontend
// pages, page-map, and locale fragments.
func Assemble(opts AssembleOptions) (AssembleResult, error) {
	return assembleOne(opts, &assembleState{
		visiting:  make(map[string]bool),
		installed: make(map[string]bool),
	})
}

func assembleOne(opts AssembleOptions, st *assembleState) (AssembleResult, error) {
	zipPath := strings.TrimSpace(opts.ZipPath)
	repoRaw := strings.TrimSpace(opts.Repo)
	switch {
	case zipPath == "" && repoRaw == "":
		return AssembleResult{}, fmt.Errorf("assemble: either zip path or repo is required")
	case zipPath != "" && repoRaw != "":
		return AssembleResult{}, fmt.Errorf("assemble: zip path and repo are mutually exclusive")
	}
	subdir, err := cleanSubdir(opts.Subdir)
	if err != nil {
		return AssembleResult{}, err
	}
	staging, err := os.MkdirTemp("", "dragz-plugin-assemble-*")
	if err != nil {
		return AssembleResult{}, err
	}
	defer os.RemoveAll(staging)

	if repoRaw != "" {
		repo, err := ParseRepoRef(repoRaw, opts.Ref)
		if err != nil {
			return AssembleResult{}, err
		}
		zipPath = filepath.Join(staging, "source.zip")
		if err := DownloadRepoArchive(context.Background(), repo, opts.Token, zipPath); err != nil {
			return AssembleResult{}, fmt.Errorf("assemble: %w", err)
		}
	}

	pkgRoot, err := unzipPlugin(zipPath, staging, subdir)
	if err != nil {
		return AssembleResult{}, err
	}
	manifest, err := LoadManifest(filepath.Join(pkgRoot, ManifestFileName))
	if err != nil {
		return AssembleResult{}, err
	}
	if err := validatePackageTree(pkgRoot); err != nil {
		return AssembleResult{}, fmt.Errorf("assemble: %w", err)
	}
	if st.visiting[manifest.ID] {
		return AssembleResult{}, fmt.Errorf("assemble: dependency cycle involving plugin %q", manifest.ID)
	}
	st.visiting[manifest.ID] = true
	defer delete(st.visiting, manifest.ID)

	pluginDir := filepath.Join(opts.Host.BackendRoot, "plugins", manifest.ID)
	if _, err := os.Stat(pluginDir); err == nil && !opts.Force {
		return AssembleResult{}, fmt.Errorf("assemble: plugins/%s already exists (pass -force to overwrite)", manifest.ID)
	} else if err != nil && !os.IsNotExist(err) {
		return AssembleResult{}, err
	}

	installedDeps, err := resolvePluginDeps(opts, manifest, st)
	if err != nil {
		return AssembleResult{}, err
	}

	ctx := context.Background()
	if err := ensureGoRequires(ctx, opts.Host.BackendRoot, manifest.GoRequires, opts.SyncDeps); err != nil {
		return AssembleResult{}, fmt.Errorf("assemble: %w", err)
	}
	if err := ensureNpmDependencies(ctx, opts.Host.RepoRoot, manifest.NpmDependencies, opts.SyncDeps); err != nil {
		return AssembleResult{}, fmt.Errorf("assemble: %w", err)
	}

	if opts.Force {
		if err := os.RemoveAll(pluginDir); err != nil {
			return AssembleResult{}, err
		}
	}

	backendSrc := filepath.Join(pkgRoot, BackendDirName)
	if _, err := os.Stat(backendSrc); err != nil {
		return AssembleResult{}, fmt.Errorf("assemble: package missing %s/: %w", BackendDirName, err)
	}
	if err := copyDir(backendSrc, pluginDir); err != nil {
		return AssembleResult{}, fmt.Errorf("assemble backend: %w", err)
	}
	if err := WriteManifest(filepath.Join(pluginDir, ManifestFileName), manifest); err != nil {
		return AssembleResult{}, err
	}

	for _, component := range manifest.Components {
		pageRel, err := componentToPageDir(component)
		if err != nil {
			return AssembleResult{}, err
		}
		src := filepath.Join(pkgRoot, FrontendPagesDir, filepath.FromSlash(pageRel))
		dst := filepath.Join(opts.Host.RepoRoot, "frontend", "admin", "src", "pages", filepath.FromSlash(pageRel))
		if _, err := os.Stat(src); err != nil {
			return AssembleResult{}, fmt.Errorf("assemble: package missing frontend page for %q: %w", component, err)
		}
		if _, err := os.Stat(dst); err == nil && !opts.Force {
			return AssembleResult{}, fmt.Errorf("assemble: frontend page %s already exists (pass -force)", pageRel)
		}
		if err := os.RemoveAll(dst); err != nil && !os.IsNotExist(err) {
			return AssembleResult{}, err
		}
		if err := copyDir(src, dst); err != nil {
			return AssembleResult{}, fmt.Errorf("assemble frontend: %w", err)
		}
	}

	for _, loc := range []string{"en.json", "zh.json"} {
		fragPath := filepath.Join(pkgRoot, FrontendLocalesDir, loc)
		fragment, err := os.ReadFile(fragPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return AssembleResult{}, err
		}
		hostLoc := filepath.Join(opts.Host.RepoRoot, "frontend", "admin", "src", "locales", loc)
		if err := mergePageLocale(hostLoc, fragment, manifest.ID); err != nil {
			return AssembleResult{}, fmt.Errorf("assemble locales %s: %w", loc, err)
		}
	}

	if !opts.SkipPatch {
		if err := PatchAllGo(filepath.Join(opts.Host.BackendRoot, "plugins", "all", "all.go"), manifest.ID); err != nil {
			return AssembleResult{}, err
		}
		entries, err := loadPageMapEntries(pkgRoot, manifest)
		if err != nil {
			return AssembleResult{}, err
		}
		for _, entry := range entries {
			if err := PatchPageMap(
				filepath.Join(opts.Host.RepoRoot, "frontend", "admin", "src", "router", "page-map.tsx"),
				filepath.Join(opts.Host.RepoRoot, "frontend", "admin", "src", "router", "page-map.test.tsx"),
				entry.Component,
				entry.Module,
				entry.Export,
			); err != nil {
				return AssembleResult{}, err
			}
		}
		// A plugin that contributes to the admin shell ships a plugin-ui.tsx
		// next to its page; register its default export in the UI registry.
		for _, component := range manifest.Components {
			pageRel, err := componentToPageDir(component)
			if err != nil {
				return AssembleResult{}, err
			}
			uiPath := filepath.Join(opts.Host.RepoRoot, "frontend", "admin", "src", "pages", filepath.FromSlash(pageRel), "plugin-ui.tsx")
			if _, err := os.Stat(uiPath); err != nil {
				continue
			}
			if err := PatchPluginUI(
				filepath.Join(opts.Host.RepoRoot, "frontend", "admin", "src", "plugins", "registry.tsx"),
				manifest.ID,
				pageRel,
			); err != nil {
				return AssembleResult{}, err
			}
		}
	}

	return AssembleResult{Manifest: manifest, PluginDir: pluginDir, InstalledDeps: installedDeps}, nil
}

// resolvePluginDeps makes sure every plugin listed in manifest.DependsOn is
// present under plugins/. Missing dependencies with a dependsOnRepos entry are
// fetched recursively when opts.WithDeps is set; otherwise it fails early with
// a hint instead of letting `go build` or startup discovery fail later.
func resolvePluginDeps(opts AssembleOptions, manifest Manifest, st *assembleState) ([]string, error) {
	var installed []string
	for _, dep := range manifest.DependsOn {
		if dep == manifest.ID {
			return nil, fmt.Errorf("assemble: plugin %q lists itself in dependsOn", manifest.ID)
		}
		if st.installed[dep] {
			continue
		}
		depDir := filepath.Join(opts.Host.BackendRoot, "plugins", dep)
		if _, err := os.Stat(depDir); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		spec, ok := manifest.DependsOnRepos[dep]
		if !ok || strings.TrimSpace(spec) == "" {
			return nil, fmt.Errorf("assemble: plugin %q depends on %q, which is not installed and has no dependsOnRepos entry in manifest.json", manifest.ID, dep)
		}
		if !opts.WithDeps {
			return nil, fmt.Errorf("assemble: plugin %q depends on %q, which is not installed; pass -with-deps to fetch %s automatically", manifest.ID, dep, spec)
		}
		depOpts, err := depAssembleOptions(opts, spec)
		if err != nil {
			return nil, fmt.Errorf("assemble: dependsOnRepos[%q]: %w", dep, err)
		}
		res, err := assembleOne(depOpts, st)
		if err != nil {
			return nil, fmt.Errorf("assemble: dependency %q: %w", dep, err)
		}
		if res.Manifest.ID != dep {
			return nil, fmt.Errorf("assemble: dependsOnRepos[%q] resolved to plugin %q", dep, res.Manifest.ID)
		}
		st.installed[dep] = true
		installed = append(installed, res.InstalledDeps...)
		installed = append(installed, dep)
	}
	return installed, nil
}

func depAssembleOptions(opts AssembleOptions, spec string) (AssembleOptions, error) {
	repoPart, sub, _ := strings.Cut(spec, "#")
	clean, err := cleanSubdir(sub)
	if err != nil {
		return AssembleOptions{}, err
	}
	depOpts := opts
	depOpts.ZipPath = ""
	depOpts.Repo = strings.TrimSpace(repoPart)
	depOpts.Ref = ""
	depOpts.Subdir = clean
	depOpts.Force = false
	return depOpts, nil
}

func unzipPlugin(zipPath, staging, subdir string) (pkgRoot string, err error) {
	clean, err := cleanSubdir(subdir)
	if err != nil {
		return "", err
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer r.Close()

	var top string
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, "/") {
			return "", fmt.Errorf("assemble: unsafe zip entry %q", f.Name)
		}
		name := filepath.Clean(filepath.FromSlash(f.Name))
		if name == "." || name == ".." || strings.HasPrefix(name, ".."+string(os.PathSeparator)) || filepath.IsAbs(name) {
			return "", fmt.Errorf("assemble: unsafe zip entry %q", f.Name)
		}
		parts := strings.Split(name, string(os.PathSeparator))
		if len(parts) == 0 {
			continue
		}
		if top == "" {
			top = parts[0]
		} else if parts[0] != top {
			return "", fmt.Errorf("assemble: zip must contain a single top-level directory")
		}
		target := filepath.Join(staging, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		if err := writeZipFile(f, target); err != nil {
			return "", err
		}
	}
	if top == "" {
		return "", fmt.Errorf("assemble: empty zip")
	}
	root := filepath.Join(staging, top)
	display := top
	if clean != "" {
		root = filepath.Join(root, clean)
		display = top + "/" + filepath.ToSlash(clean)
	}
	if _, err := os.Stat(filepath.Join(root, ManifestFileName)); err != nil {
		return "", fmt.Errorf("assemble: %s missing under %s", ManifestFileName, display)
	}
	return root, nil
}

// cleanSubdir normalises an optional subdirectory inside the archive and
// rejects absolute or escaping paths.
func cleanSubdir(subdir string) (string, error) {
	sub := strings.TrimSpace(subdir)
	if sub == "" {
		return "", nil
	}
	clean := filepath.Clean(filepath.FromSlash(sub))
	if filepath.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("assemble: invalid subdir %q", subdir)
	}
	return clean, nil
}

func writeZipFile(f *zip.File, target string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, rc)
	return err
}

// PatchAllGo registers plugins/<id> in plugins/all/all.go (idempotent).
func PatchAllGo(path, id string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	src := strings.ReplaceAll(string(data), "\r\n", "\n")
	if strings.Contains(src, id+".Plugin{}") && strings.Contains(src, "plugins/"+id+"\"") {
		return nil
	}
	importLine := fmt.Sprintf("\t\"dragz-admin/backend/plugins/%s\"\n", id)
	if !strings.Contains(src, "plugins/"+id+"\"") {
		importBlock := regexp.MustCompile(`(?s)(import \(\n)(.*?)(\n\))`)
		m := importBlock.FindStringSubmatch(src)
		if m == nil {
			return fmt.Errorf("cannot find import block in %s", path)
		}
		imports := m[2]
		if !strings.HasSuffix(imports, "\n") {
			imports += "\n"
		}
		imports += importLine
		src = importBlock.ReplaceAllString(src, m[1]+imports+m[3])
	}
	marker := "\t\t// scaffold:insert"
	if !strings.Contains(src, marker) {
		return fmt.Errorf("%s: missing // scaffold:insert marker", path)
	}
	if !strings.Contains(src, id+".Plugin{}") {
		insert := fmt.Sprintf("\t\t%s.Plugin{},\n%s", id, marker)
		src = strings.Replace(src, marker, insert, 1)
	}
	return os.WriteFile(path, []byte(src), 0o644)
}

// PatchPageMap inserts a lazy page-map entry and updates the component test list.
func PatchPageMap(pageMapPath, testPath, component, pageImportRel, exportName string) error {
	pm, err := os.ReadFile(pageMapPath)
	if err != nil {
		return err
	}
	if bytes.Contains(pm, []byte("'"+component+"'")) {
		// already mapped
	} else {
		entry := fmt.Sprintf("  '%s': named(() => import('@/pages/%s'), '%s'),\n", component, filepath.ToSlash(pageImportRel), exportName)
		const anchor = "  '/profile/index':"
		if !bytes.Contains(pm, []byte(anchor)) {
			return fmt.Errorf("page-map.tsx: cannot find insertion anchor %q", anchor)
		}
		pm = bytes.Replace(pm, []byte(anchor), []byte(entry+anchor), 1)
		if err := os.WriteFile(pageMapPath, pm, 0o644); err != nil {
			return err
		}
	}

	if testPath == "" {
		return nil
	}
	testData, err := os.ReadFile(testPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	s := string(testData)
	if strings.Contains(s, "'"+component+"'") {
		return nil
	}
	const needle = "const backendComponents"
	decl := strings.Index(s, needle)
	if decl < 0 {
		return nil
	}
	open := strings.Index(s[decl:], "[")
	if open < 0 {
		return nil
	}
	openAt := decl + open
	closeRel := strings.Index(s[openAt:], "]")
	if closeRel < 0 {
		return nil
	}
	closeAt := openAt + closeRel
	lineStart := strings.LastIndex(s[:closeAt], "\n") + 1
	if strings.TrimSpace(s[lineStart:closeAt]) == "" {
		// Multi-line list: append a line with the same indent as the previous
		// entry, keeping the closing bracket on its own line.
		indent := "  "
		if lineStart > 0 {
			prevEnd := lineStart - 1
			prevStart := strings.LastIndex(s[:prevEnd], "\n") + 1
			prev := s[prevStart:prevEnd]
			if n := len(prev) - len(strings.TrimLeft(prev, " \t")); n > 0 {
				indent = prev[:n]
			}
		}
		s = s[:lineStart] + indent + "'" + component + "',\n" + s[lineStart:]
	} else {
		s = s[:closeAt] + ",'" + component + "'" + s[closeAt:]
	}
	return os.WriteFile(testPath, []byte(s), 0o644)
}

func exportNameFromID(id string) string {
	var b strings.Builder
	upper := true
	for _, r := range id {
		if r == '_' || r == '-' {
			upper = true
			continue
		}
		if upper {
			if r >= 'a' && r <= 'z' {
				b.WriteByte(byte(r - 'a' + 'A'))
			} else {
				b.WriteRune(r)
			}
			upper = false
		} else {
			b.WriteRune(r)
		}
	}
	b.WriteString("Page")
	return b.String()
}
