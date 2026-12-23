package pluginapi

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// depRunner executes go get / npm install. Tests replace it to avoid network
// and toolchain access.
var depRunner = func(ctx context.Context, dir, bin string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = os.Environ()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// forbiddenPackageFiles are files that would turn a plugin package into a
// separate Go module or npm project. Dependencies must be declared in
// manifest.json instead so the host controls go.mod / package.json.
var forbiddenPackageFiles = map[string]string{
	"go.mod":            "declare third-party Go modules in manifest.json goRequires",
	"go.sum":            "declare third-party Go modules in manifest.json goRequires",
	"go.work":           "declare third-party Go modules in manifest.json goRequires",
	"go.work.sum":       "declare third-party Go modules in manifest.json goRequires",
	"package.json":      "declare third-party npm packages in manifest.json npmDependencies",
	"package-lock.json": "declare third-party npm packages in manifest.json npmDependencies",
	"pnpm-lock.yaml":    "declare third-party npm packages in manifest.json npmDependencies",
	"yarn.lock":         "declare third-party npm packages in manifest.json npmDependencies",
}

// validatePackageTree rejects nested module/project manifests inside a plugin
// package.
func validatePackageTree(pkgRoot string) error {
	return filepath.WalkDir(pkgRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		hint, bad := forbiddenPackageFiles[d.Name()]
		if !bad {
			return nil
		}
		rel, relErr := filepath.Rel(pkgRoot, path)
		if relErr != nil {
			rel = path
		}
		return fmt.Errorf("%s is not allowed in a plugin package; %s", filepath.ToSlash(rel), hint)
	})
}

type goRequire struct {
	Path    string
	Version string
}

// parseGoRequires splits "module@version" entries. Manifest.Validate already
// checks the format; this is the shared parser used by assemble.
func parseGoRequires(entries []string) ([]goRequire, error) {
	out := make([]goRequire, 0, len(entries))
	for _, raw := range entries {
		entry := strings.TrimSpace(raw)
		at := strings.LastIndex(entry, "@")
		if at <= 0 || at == len(entry)-1 {
			return nil, fmt.Errorf("invalid goRequires entry %q (want module@version)", raw)
		}
		out = append(out, goRequire{Path: entry[:at], Version: normalizeSemver(entry[at+1:])})
	}
	return out, nil
}

// hostGoRequires parses backend/go.mod into module path → required version.
func hostGoRequires(goModPath string) (map[string]string, error) {
	data, err := os.ReadFile(goModPath)
	if err != nil {
		return nil, err
	}
	f, err := modfile.ParseLax(goModPath, data, nil)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", goModPath, err)
	}
	reqs := make(map[string]string, len(f.Require))
	for _, r := range f.Require {
		reqs[r.Mod.Path] = r.Mod.Version
	}
	return reqs, nil
}

// missingGoRequires returns declared modules whose version in the host go.mod
// is absent or lower than required.
func missingGoRequires(backendRoot string, entries []string) ([]goRequire, error) {
	reqs, err := parseGoRequires(entries)
	if err != nil {
		return nil, err
	}
	if len(reqs) == 0 {
		return nil, nil
	}
	host, err := hostGoRequires(filepath.Join(backendRoot, "go.mod"))
	if err != nil {
		return nil, err
	}
	var missing []goRequire
	for _, req := range reqs {
		have, ok := host[req.Path]
		if ok && semver.Compare(normalizeSemver(have), req.Version) >= 0 {
			continue
		}
		missing = append(missing, req)
	}
	return missing, nil
}

// ensureGoRequires verifies manifest.goRequires against backend/go.mod. With
// sync it runs `go get` for missing modules; without sync it returns an error
// listing the exact command.
func ensureGoRequires(ctx context.Context, backendRoot string, entries []string, sync bool) error {
	missing, err := missingGoRequires(backendRoot, entries)
	if err != nil {
		return err
	}
	if len(missing) == 0 {
		return nil
	}
	args := make([]string, 0, len(missing))
	labels := make([]string, 0, len(missing))
	for _, req := range missing {
		arg := req.Path + "@" + req.Version
		args = append(args, arg)
		labels = append(labels, arg)
	}
	if !sync {
		return fmt.Errorf("missing Go modules in backend/go.mod: %s; run \"cd backend && go get %s\" or pass -sync-deps",
			strings.Join(labels, ", "), strings.Join(args, " "))
	}
	out, runErr := depRunner(ctx, backendRoot, "go", append([]string{"get"}, args...)...)
	if runErr != nil {
		return fmt.Errorf("go get %s: %w%s", strings.Join(args, " "), runErr, formatCommandOutput(out))
	}
	if still, err := missingGoRequires(backendRoot, entries); err != nil {
		return err
	} else if len(still) > 0 {
		labels = labels[:0]
		for _, req := range still {
			labels = append(labels, req.Path+"@"+req.Version)
		}
		return fmt.Errorf("go get finished but backend/go.mod still misses: %s", strings.Join(labels, ", "))
	}
	return nil
}

type npmPackageFile struct {
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

// ensureNpmDependencies verifies manifest.npmDependencies against
// frontend/admin/package.json. With sync it merges missing entries and runs
// `npm install`; without sync it returns an error listing the exact command.
func ensureNpmDependencies(ctx context.Context, repoRoot string, deps map[string]string, sync bool) error {
	if len(deps) == 0 {
		return nil
	}
	adminDir := filepath.Join(repoRoot, "frontend", "admin")
	pkgPath := filepath.Join(adminDir, "package.json")
	present, err := readNpmPackages(pkgPath)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(deps))
	for name := range deps {
		names = append(names, name)
	}
	sort.Strings(names)
	missing := make(map[string]string)
	labels := make([]string, 0, len(deps))
	for _, name := range names {
		if _, ok := present[name]; ok {
			continue
		}
		missing[name] = deps[name]
		labels = append(labels, name+"@"+deps[name])
	}
	if len(missing) == 0 {
		return nil
	}
	if !sync {
		return fmt.Errorf("missing npm packages in frontend/admin/package.json: %s; run \"cd frontend/admin && npm install %s\" or pass -sync-deps",
			strings.Join(labels, ", "), strings.Join(labels, " "))
	}
	if err := mergePackageDependencies(pkgPath, missing); err != nil {
		return err
	}
	out, runErr := depRunner(ctx, adminDir, "npm", "install")
	if runErr != nil {
		return fmt.Errorf("npm install: %w%s", runErr, formatCommandOutput(out))
	}
	if after, err := readNpmPackages(pkgPath); err != nil {
		return err
	} else if len(after) == 0 {
		return fmt.Errorf("npm install finished but %s is unreadable", pkgPath)
	}
	return nil
}

// readNpmPackages returns the union of dependencies and devDependencies.
func readNpmPackages(pkgPath string) (map[string]string, error) {
	data, err := os.ReadFile(pkgPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", pkgPath, err)
	}
	var pkg npmPackageFile
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", pkgPath, err)
	}
	all := make(map[string]string, len(pkg.Dependencies)+len(pkg.DevDependencies))
	for name, ver := range pkg.DevDependencies {
		all[name] = ver
	}
	for name, ver := range pkg.Dependencies {
		all[name] = ver
	}
	return all, nil
}

// mergePackageDependencies inserts entries into the "dependencies" object of
// package.json while preserving the rest of the file's formatting.
func mergePackageDependencies(pkgPath string, deps map[string]string) error {
	raw, err := os.ReadFile(pkgPath)
	if err != nil {
		return err
	}
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")
	keyIdx := strings.Index(s, `"dependencies"`)
	if keyIdx < 0 {
		return fmt.Errorf("%s: cannot find dependencies object", pkgPath)
	}
	openRel := strings.Index(s[keyIdx:], "{")
	if openRel < 0 {
		return fmt.Errorf("%s: cannot find dependencies object", pkgPath)
	}
	openIdx := keyIdx + openRel
	closeIdx, err := findMatchingBrace(s, openIdx)
	if err != nil {
		return fmt.Errorf("%s: %w", pkgPath, err)
	}

	names := make([]string, 0, len(deps))
	for name := range deps {
		names = append(names, name)
	}
	sort.Strings(names)
	lines := make([]string, 0, len(names))
	for _, name := range names {
		k, _ := json.Marshal(name)
		v, _ := json.Marshal(deps[name])
		lines = append(lines, "    "+string(k)+": "+string(v))
	}
	inner := strings.TrimRight(s[openIdx+1:closeIdx], " \t\r\n")
	switch {
	case strings.TrimSpace(inner) == "":
		inner = ""
	case !strings.HasSuffix(inner, ",") && !strings.HasSuffix(inner, "{"):
		inner += ","
	}
	newInner := inner + "\n" + strings.Join(lines, ",\n") + "\n  "
	updated := s[:openIdx+1] + newInner + s[closeIdx:]
	var check npmPackageFile
	if err := json.Unmarshal([]byte(updated), &check); err != nil {
		return fmt.Errorf("%s: merge produced invalid JSON: %w", pkgPath, err)
	}
	return os.WriteFile(pkgPath, []byte(updated), 0o644)
}

func formatCommandOutput(out string) string {
	out = strings.TrimSpace(out)
	if out == "" {
		return ""
	}
	if len(out) > 2000 {
		out = out[len(out)-2000:]
	}
	return ": " + out
}
