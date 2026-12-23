package pluginapi

// Conventional paths inside a delivered plugin package (relative to the
// package root plugin-<id>-v<ver>/).
const (
	ManifestFileName   = "manifest.json"
	BackendDirName     = "backend"
	FrontendDirName    = "frontend"
	FrontendPagesDir   = "frontend/pages"
	FrontendLocalesDir = "frontend/locales"
	// FrontendPageMapFile records every page-map entry the plugin owns
	// (component → module/export), including fixed routes that are not menu
	// pages. Optional: packages without it fall back to manifest components.
	FrontendPageMapFile = "frontend/page-map.json"
)
