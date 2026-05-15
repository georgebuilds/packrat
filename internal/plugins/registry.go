package plugins

import (
	"os"
	"path/filepath"
	"strings"
)

// KnownManifests maps manifest filenames to plugin names.
var KnownManifests = map[string]string{
	"package.json":      "npm",
	"package-lock.json": "npm",
	"Cargo.toml":        "cargo",
	"Cargo.lock":        "cargo",
	"go.mod":            "go-mod",
	"go.sum":            "go-mod",
	"composer.json":     "composer",
	"composer.lock":     "composer",
	"requirements.txt":  "pip",
	"Pipfile":           "pip",
	"Gemfile":           "bundler",
	"Gemfile.lock":      "bundler",
}

type PluginMatch struct {
	Plugin       string
	ManifestFile string
}

type PluginInfo struct {
	Name   string
	Source string // "user" or "builtin"
	Path   string
}

// DetectPlugins scans a repo for known manifest files.
// Returns one match per plugin (first manifest seen wins).
func DetectPlugins(repoPath string) []PluginMatch {
	var matches []PluginMatch
	seen := make(map[string]bool)

	for manifest, plugin := range KnownManifests {
		manifestPath := filepath.Join(repoPath, manifest)
		if fileExists(manifestPath) {
			if !seen[plugin] {
				matches = append(matches, PluginMatch{
					Plugin:       plugin,
					ManifestFile: manifestPath,
				})
				seen[plugin] = true
			}
		}
	}

	return matches
}

// ListAvailable returns all plugins (built-in + user).
// User plugins override built-in plugins of the same name.
func ListAvailable() []PluginInfo {
	var plugins []PluginInfo
	seen := make(map[string]bool)

	home, _ := os.UserHomeDir()
	userDir := filepath.Join(home, ".packrat", "plugins")
	if dirExists(userDir) {
		entries, _ := os.ReadDir(userDir)
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".sh") {
				continue
			}
			name := strings.TrimSuffix(entry.Name(), ".sh")
			plugins = append(plugins, PluginInfo{
				Name:   name,
				Source: "user",
				Path:   filepath.Join(userDir, entry.Name()),
			})
			seen[name] = true
		}
	}

	builtinDir := getBuiltinPluginDir()
	if dirExists(builtinDir) {
		entries, _ := os.ReadDir(builtinDir)
		for _, entry := range entries {
			if !strings.HasSuffix(entry.Name(), ".sh") {
				continue
			}
			name := strings.TrimSuffix(entry.Name(), ".sh")
			if seen[name] {
				continue
			}
			plugins = append(plugins, PluginInfo{
				Name:   name,
				Source: "builtin",
				Path:   filepath.Join(builtinDir, entry.Name()),
			})
		}
	}

	return plugins
}
