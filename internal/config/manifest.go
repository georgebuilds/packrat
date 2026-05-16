package config

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
)

type WikiPage struct {
	URL     string `toml:"url"`
	Name    string `toml:"name"`
	Enabled bool   `toml:"enabled"`
	// Depth is the number of hops of related-article fetches to follow from
	// the root page. 0 (or omitted) archives only this page; the runtime
	// crawler clamps the effective depth to MaxWikiDepth.
	Depth int `toml:"depth,omitempty"`
}

// MaxWikiDepth caps WikiPage.Depth at both manifest-validation and
// runtime-crawl boundaries (defense in depth).
const MaxWikiDepth = 3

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
	// Clamp WikiPage.Depth at the manifest boundary so consumers don't have
	// to repeat the bounds check. Runtime crawl re-clamps as defense in depth.
	for i := range m.WikiPages {
		if m.WikiPages[i].Depth < 0 {
			m.WikiPages[i].Depth = 0
		}
		if m.WikiPages[i].Depth > MaxWikiDepth {
			m.WikiPages[i].Depth = MaxWikiDepth
		}
	}
	return &m, nil
}

// WriteManifest atomically writes the manifest to path. It encodes to a
// sibling temp file, fsyncs, and renames over the target so that a crash
// mid-encode never leaves a truncated/empty manifest behind.
func WriteManifest(path string, m *Manifest) (err error) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	// Make sure the temp file is cleaned up on any error path.
	defer func() {
		if err != nil {
			_ = os.Remove(tmpName)
		}
	}()

	if encErr := toml.NewEncoder(tmp).Encode(m); encErr != nil {
		_ = tmp.Close()
		return encErr
	}
	if syncErr := tmp.Sync(); syncErr != nil {
		_ = tmp.Close()
		return syncErr
	}
	if closeErr := tmp.Close(); closeErr != nil {
		return closeErr
	}
	return os.Rename(tmpName, path)
}

// withManifestLock serialises read-modify-write operations on the manifest
// across processes using a sibling lockfile created with O_CREATE|O_EXCL.
// The lock is released when fn returns. lockTimeout bounds how long we will
// wait for a stale-looking lock before giving up.
func withManifestLock(path string, fn func() error) error {
	lockPath := path + ".lock"
	const (
		pollInterval = 50 * time.Millisecond
		lockTimeout  = 10 * time.Second
	)
	deadline := time.Now().Add(lockTimeout)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = f.Close()
			defer os.Remove(lockPath) //nolint:errcheck
			return fn()
		}
		if !os.IsExist(err) {
			return fmt.Errorf("acquiring manifest lock: %w", err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("manifest lock %s held for more than %s; remove it manually if no other packrat process is running", lockPath, lockTimeout)
		}
		time.Sleep(pollInterval)
	}
}

// AddRepo appends repo to the manifest at path.
// Returns an error if the manifest does not exist (run the TUI wizard first)
// or if a repo with the same URL is already present.
func AddRepo(path string, repo Repo) error {
	return withManifestLock(path, func() error {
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
	})
}
