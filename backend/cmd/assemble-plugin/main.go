// Command assemble-plugin installs an independently delivered plugin into the
// host monorepo at build time (plugins/<id>, plugins/all, page-map, locales).
// The source is either a local delivery zip or a GitHub repository that holds
// the package layout (manifest.json, backend/, frontend/) at its root.
//
//	go run ./cmd/assemble-plugin -zip plugin-demo-v0.1.0.zip [-force]
//	go run ./cmd/assemble-plugin -repo https://github.com/acme/dragz-plugin-demo [-ref v0.1.0] [-subdir plugins/demo]
//	go run ./cmd/assemble-plugin -repo acme/dragz-plugin-demo -with-deps -sync-deps
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"dragz-admin/backend/pluginapi"
)

func main() {
	zipPath := flag.String("zip", "", "plugin delivery zip (mutually exclusive with -repo)")
	repo := flag.String("repo", "", "GitHub repository URL or owner/repo holding the package layout (mutually exclusive with -zip)")
	ref := flag.String("ref", "", "branch, tag, or commit for -repo (default: repository default branch)")
	subdir := flag.String("subdir", "", "subdirectory inside the repo holding manifest.json (for monorepos)")
	token := flag.String("token", "", "GitHub token for private repositories (default: $GITHUB_TOKEN or $GH_TOKEN)")
	force := flag.Bool("force", false, "overwrite existing plugin sources and frontend pages")
	syncDeps := flag.Bool("sync-deps", false, "install missing Go/npm dependencies declared in manifest.json (runs go get / npm install)")
	withDeps := flag.Bool("with-deps", false, "fetch missing dependency plugins declared in manifest.json dependsOnRepos")
	flag.Parse()

	if err := run(*zipPath, *repo, *ref, *subdir, resolveToken(*token), *force, *syncDeps, *withDeps); err != nil {
		fmt.Fprintf(os.Stderr, "assemble-plugin: %v\n", err)
		os.Exit(1)
	}
}

func resolveToken(flagValue string) string {
	if t := strings.TrimSpace(flagValue); t != "" {
		return t
	}
	if t := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); t != "" {
		return t
	}
	return strings.TrimSpace(os.Getenv("GH_TOKEN"))
}

func run(zipPath, repo, ref, subdir, token string, force, syncDeps, withDeps bool) error {
	host, err := pluginapi.ResolveHostPaths("")
	if err != nil {
		return err
	}
	source := ""
	if strings.TrimSpace(repo) != "" {
		parsed, err := pluginapi.ParseRepoRef(repo, ref)
		if err != nil {
			return err
		}
		source = parsed.String()
		if subdir = strings.TrimSpace(subdir); subdir != "" {
			source += " (" + subdir + ")"
		}
	}
	res, err := pluginapi.Assemble(pluginapi.AssembleOptions{
		Host:     host,
		ZipPath:  zipPath,
		Repo:     repo,
		Ref:      ref,
		Subdir:   subdir,
		Token:    token,
		Force:    force,
		SyncDeps: syncDeps,
		WithDeps: withDeps,
	})
	if err != nil {
		return err
	}
	if source != "" {
		fmt.Printf("assemble-plugin: installed %s@%s from %s into %s\n", res.Manifest.ID, res.Manifest.Version, source, res.PluginDir)
	} else {
		fmt.Printf("assemble-plugin: installed %s@%s into %s\n", res.Manifest.ID, res.Manifest.Version, res.PluginDir)
	}
	if len(res.InstalledDeps) > 0 {
		fmt.Printf("assemble-plugin: also installed dependency plugins: %s\n", strings.Join(res.InstalledDeps, ", "))
	}
	fmt.Println("assemble-plugin: next — bash scripts/check-imports.sh && go build ./... && go run ./cmd/gen-api")
	fmt.Println("assemble-plugin: then enable the plugin in 插件管理 (install/upgrade requires a rebuild)")
	return nil
}
