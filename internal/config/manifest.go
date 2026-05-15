package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

type WikiPage struct {
	URL     string `toml:"url"`
	Name    string `toml:"name"`
	Enabled bool   `toml:"enabled"`
}

type Feed struct {
	URL     string `toml:"url"`
	Name    string `toml:"name"`
	Type    string `toml:"type"` // "rss" or "atom"
	Enabled bool   `toml:"enabled"`
}

type OSMRegion struct {
	Name    string  `toml:"name"`
	Source  string  `toml:"source"` // "geofabrik" or "custom"
	URL     string  `toml:"url,omitempty"`
	MinLat  float64 `toml:"min_lat,omitempty"`
	MinLng  float64 `toml:"min_lng,omitempty"`
	MaxLat  float64 `toml:"max_lat,omitempty"`
	MaxLng  float64 `toml:"max_lng,omitempty"`
	Enabled bool    `toml:"enabled"`
}

type Manifest struct {
	Settings   Settings    `toml:"settings"`
	Repos      []Repo      `toml:"repos"`
	Snapshots  []Snapshot  `toml:"snapshots"`
	WikiPages  []WikiPage  `toml:"wiki_pages"`
	Feeds      []Feed      `toml:"feeds"`
	OSMRegions []OSMRegion `toml:"osm_regions"`
}

type Settings struct {
	StorageBase string `toml:"storage_base"`
}

type Repo struct {
	URL               string   `toml:"url"`
	Branches          []string `toml:"branches"` // empty = all branches (via --mirror)
	LFS               bool     `toml:"lfs"`      // fetch Git LFS objects
	Enabled           bool     `toml:"enabled"`
	ResolveDeps       bool     `toml:"resolve_deps,omitempty"`       // auto-detect dependency plugins
	DependencyPlugins []string `toml:"dependency_plugins,omitempty"` // explicit plugin list (overrides auto-detect)
}

type Snapshot struct {
	URL     string `toml:"url"`
	Name    string `toml:"name"`
	Enabled bool   `toml:"enabled"`
}

// DefaultManifestPath returns ~/.packrat/packrat.toml.
func DefaultManifestPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".packrat", "packrat.toml"), nil
}

func LoadManifest(path string) (*Manifest, error) {
	var m Manifest
	if _, err := toml.DecodeFile(path, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func WriteManifest(path string, m *Manifest) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return toml.NewEncoder(f).Encode(m)
}

// AddRepo appends repo to the manifest at path.
// Returns an error if the manifest does not exist (run the TUI wizard first)
// or if a repo with the same URL is already present.
func AddRepo(path string, repo Repo) error {
	m, err := LoadManifest(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("manifest not found at %s — run packrat to complete setup first", path)
		}
		return fmt.Errorf("loading manifest: %w", err)
	}
	for _, r := range m.Repos {
		if r.URL == repo.URL {
			return fmt.Errorf("repo %s is already in the manifest", repo.URL)
		}
	}
	m.Repos = append(m.Repos, repo)
	return WriteManifest(path, m)
}
