package pluginapi

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"dragz-admin/backend/internal/plugin"
)

var (
	goModulePathPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~/-]*$`)
	npmPackagePattern   = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)
)

// Manifest is the on-disk contract for an independently delivered plugin
// package (plugin-<id>-v<semver>/manifest.json).
type Manifest struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description,omitempty"`
	DependsOn   []string `json:"dependsOn,omitempty"`
	// DependsOnRepos maps a plugin id from DependsOn to the GitHub repository
	// that delivers it, optionally with "#subdir" for monorepos, e.g.
	// "https://github.com/acme/dragz-plugin-notice#plugins/notice".
	DependsOnRepos map[string]string `json:"dependsOnRepos,omitempty"`
	// GoRequires lists third-party Go modules as "module@version"; assemble
	// checks them against the host backend/go.mod.
	GoRequires []string `json:"goRequires,omitempty"`
	// NpmDependencies lists extra admin npm packages as name → version range;
	// assemble checks them against frontend/admin/package.json.
	NpmDependencies map[string]string `json:"npmDependencies,omitempty"`
	// EngineRange is a space-separated list of constraints against
	// EngineVersion, e.g. ">=1.0.0 <2.0.0". Empty means DefaultEngineRange.
	EngineRange string   `json:"engineRange"`
	Components  []string `json:"components"`
	Builtin     bool     `json:"builtin,omitempty"`
}

// LoadManifest reads and validates a manifest.json file.
func LoadManifest(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("parse manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

// WriteManifest writes m as indented JSON.
func WriteManifest(path string, m Manifest) error {
	if err := m.Validate(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

// Validate checks id/version/components and that EngineVersion satisfies
// EngineRange.
func (m Manifest) Validate() error {
	if !plugin.ValidID(m.ID) {
		return fmt.Errorf("manifest: invalid id %q (want ^[a-z][a-z0-9]{2,15}$)", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return fmt.Errorf("manifest: name is required")
	}
	if err := validateSemver(m.Version); err != nil {
		return fmt.Errorf("manifest: version: %w", err)
	}
	rangeExpr := strings.TrimSpace(m.EngineRange)
	if rangeExpr == "" {
		rangeExpr = DefaultEngineRange
	}
	ok, err := SatisfiesEngineRange(EngineVersion, rangeExpr)
	if err != nil {
		return fmt.Errorf("manifest: engineRange: %w", err)
	}
	if !ok {
		return fmt.Errorf("manifest: host engine %s does not satisfy engineRange %q", EngineVersion, rangeExpr)
	}
	if len(m.Components) == 0 {
		return fmt.Errorf("manifest: components must list at least one admin page path")
	}
	for _, c := range m.Components {
		if !strings.HasPrefix(c, "/") || strings.Contains(c, "..") {
			return fmt.Errorf("manifest: invalid component %q (want absolute path like /demo/index)", c)
		}
	}
	for _, dep := range m.DependsOn {
		if !plugin.ValidID(dep) {
			return fmt.Errorf("manifest: invalid dependsOn id %q", dep)
		}
	}
	depSet := make(map[string]bool, len(m.DependsOn))
	for _, dep := range m.DependsOn {
		depSet[dep] = true
	}
	for depID, spec := range m.DependsOnRepos {
		if !plugin.ValidID(depID) {
			return fmt.Errorf("manifest: invalid dependsOnRepos id %q", depID)
		}
		if !depSet[depID] {
			return fmt.Errorf("manifest: dependsOnRepos[%q] must also be listed in dependsOn", depID)
		}
		spec = strings.TrimSpace(spec)
		if spec == "" {
			return fmt.Errorf("manifest: dependsOnRepos[%q] is empty", depID)
		}
		repoPart, sub, _ := strings.Cut(spec, "#")
		if _, err := ParseRepoRef(repoPart, ""); err != nil {
			return fmt.Errorf("manifest: dependsOnRepos[%q]: %w", depID, err)
		}
		if _, err := cleanSubdir(sub); err != nil {
			return fmt.Errorf("manifest: dependsOnRepos[%q]: %w", depID, err)
		}
	}
	seenGo := make(map[string]bool, len(m.GoRequires))
	for _, entry := range m.GoRequires {
		e := strings.TrimSpace(entry)
		at := strings.LastIndex(e, "@")
		if at <= 0 || at == len(e)-1 {
			return fmt.Errorf("manifest: invalid goRequires entry %q (want module@version)", entry)
		}
		mod, ver := e[:at], e[at+1:]
		if !goModulePathPattern.MatchString(mod) {
			return fmt.Errorf("manifest: invalid goRequires module %q", mod)
		}
		if err := validateSemver(ver); err != nil {
			return fmt.Errorf("manifest: goRequires %q: %w", entry, err)
		}
		if seenGo[mod] {
			return fmt.Errorf("manifest: goRequires lists %q more than once", mod)
		}
		seenGo[mod] = true
	}
	for name, ver := range m.NpmDependencies {
		if !npmPackagePattern.MatchString(name) {
			return fmt.Errorf("manifest: invalid npmDependencies package %q", name)
		}
		v := strings.TrimSpace(ver)
		if v == "" || strings.HasPrefix(v, "-") || strings.ContainsAny(v, "\r\n\t") {
			return fmt.Errorf("manifest: invalid npmDependencies version for %q: %q", name, ver)
		}
	}
	if m.Builtin {
		return fmt.Errorf("manifest: builtin plugins are not delivered as packages")
	}
	return nil
}

// PackageDirName returns the conventional top-level folder name inside a zip.
func (m Manifest) PackageDirName() string {
	return fmt.Sprintf("plugin-%s-v%s", m.ID, m.Version)
}
