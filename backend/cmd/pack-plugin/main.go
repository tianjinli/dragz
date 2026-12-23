// Command pack-plugin builds an independently deliverable plugin zip (or an
// unpacked repository layout ready to push to GitHub) from a plugin already
// present in the host tree (backend/plugins/<id> + admin pages).
//
//	go run ./cmd/pack-plugin -id demo [-o dist/plugin-demo-v0.1.0.zip]
//	go run ./cmd/pack-plugin -id demo -dir dist/repo-demo
package main

import (
	"flag"
	"fmt"
	"os"

	"dragz-admin/backend/pluginapi"
)

func main() {
	id := flag.String("id", "", "plugin id (required)")
	out := flag.String("o", "", "output zip path (default: ./plugin-<id>-v<ver>.zip)")
	dir := flag.String("dir", "", "write an unpacked repository layout to this directory (manifest.json at root) instead of a zip")
	flag.Parse()

	if err := run(*id, *out, *dir); err != nil {
		fmt.Fprintf(os.Stderr, "pack-plugin: %v\n", err)
		os.Exit(1)
	}
}

func run(id, out, dir string) error {
	host, err := pluginapi.ResolveHostPaths("")
	if err != nil {
		return err
	}
	path, err := pluginapi.Pack(pluginapi.PackOptions{
		Host:      host,
		PluginID:  id,
		OutputZip: out,
		OutputDir: dir,
	})
	if err != nil {
		return err
	}
	if dir != "" {
		fmt.Printf("pack-plugin: wrote repository layout to %s\n", path)
		fmt.Println("pack-plugin: push the directory contents to a GitHub repo, then install with go run ./cmd/assemble-plugin -repo <url>")
		return nil
	}
	fmt.Printf("pack-plugin: wrote %s\n", path)
	fmt.Println("pack-plugin: install with go run ./cmd/assemble-plugin -zip <path>")
	return nil
}
