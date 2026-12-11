package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/georgebuilds/packrat/internal/storage"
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

// HFModel is a HuggingFace Hub model repository mirrored via git+LFS. The
// canonical clone URL is https://huggingface.co/{owner}/{name}; it is fetched
// through the same internal/git infrastructure as a regular Repo with LFS=true.
type HFModel struct {
	Owner    string `toml:"owner"`              // e.g. "meta-llama"
	Name     string `toml:"name"`               // e.g. "Llama-3.2-1B"
	Revision string `toml:"revision,omitempty"` // git ref; default "main"
	Enabled  bool   `toml:"enabled"`
}

// URL returns the canonical clone URL: https://huggingface.co/{owner}/{name}.
func (m HFModel) URL() string { return "https://huggingface.co/" + m.Owner + "/" + m.Name }

// DisplayName returns "{owner}/{name}" for menus and logs.
func (m HFModel) DisplayName() string { return m.Owner + "/" + m.Name }

type Manifest struct {
	Settings   Settings    `toml:"settings"`
	Repos      []Repo      `toml:"repos"`
	Snapshots  []Snapshot  `toml:"snapshots"`
	WikiPages  []WikiPage  `toml:"wiki_pages"`
	Feeds      []Feed      `toml:"feeds"`
	OSMRegions []OSMRegion `toml:"osm_regions"`
	HFModels   []HFModel   `toml:"hf_models"`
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

func withManifestLock(path string, fn func() error) error {
	return storage.WithFileLock(path+".lock", "manifest", fn)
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

// validateHFModel enforces the safe-segment constraints we lean on when
// building filesystem paths and clone URLs: owner/name must be non-empty and
// must not contain a slash, whitespace, or any path-traversal sentinel.
func validateHFModel(m HFModel) error {
	for _, f := range []struct {
		field, value string
	}{{"owner", m.Owner}, {"name", m.Name}} {
		v := strings.TrimSpace(f.value)
		if v == "" {
			return fmt.Errorf("hf_model.%s is required", f.field)
		}
		if v != f.value {
			return fmt.Errorf("hf_model.%s contains leading/trailing whitespace", f.field)
		}
		if strings.ContainsAny(v, " \t\n\r/\\") {
			return fmt.Errorf("hf_model.%s %q contains a separator or whitespace", f.field, v)
		}
		if v == "." || v == ".." || strings.HasPrefix(v, ".") {
			return fmt.Errorf("hf_model.%s %q is not a safe path segment", f.field, v)
		}
	}
	return nil
}

// AddHFModel appends a HuggingFace model entry to the manifest at path.
// Returns an error for missing manifest, invalid owner/name, or duplicates
// (matched on owner/name).
func AddHFModel(path string, m HFModel) error {
	if err := validateHFModel(m); err != nil {
		return err
	}
	return withManifestLock(path, func() error {
		mf, err := LoadManifest(path)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("manifest not found at %s — run packrat to complete setup first", path)
			}
			return fmt.Errorf("loading manifest: %w", err)
		}
		for _, e := range mf.HFModels {
			if e.Owner == m.Owner && e.Name == m.Name {
				return fmt.Errorf("hf model %s is already in the manifest", m.DisplayName())
			}
		}
		mf.HFModels = append(mf.HFModels, m)
		return WriteManifest(path, mf)
	})
}

// ToggleHFModel flips the Enabled flag on the matching {owner,name} entry and
// rewrites the manifest. Returns os.ErrNotExist-equivalent if no match exists.
func ToggleHFModel(path, owner, name string) error {
	return withManifestLock(path, func() error {
		mf, err := LoadManifest(path)
		if err != nil {
			return err
		}
		for i := range mf.HFModels {
			if mf.HFModels[i].Owner == owner && mf.HFModels[i].Name == name {
				mf.HFModels[i].Enabled = !mf.HFModels[i].Enabled
				return WriteManifest(path, mf)
			}
		}
		return fmt.Errorf("hf model %s/%s not found in manifest", owner, name)
	})
}

// AddOSMRegion appends a region while holding the manifest writer lock.
func AddOSMRegion(manifestPath string, region OSMRegion) error {
	return withManifestLock(manifestPath, func() error {
		mf, err := LoadManifest(manifestPath)
		if err != nil {
			return err
		}
		for _, r := range mf.OSMRegions {
			if r.Name == region.Name {
				return fmt.Errorf("region %q already in manifest", region.Name)
			}
		}
		mf.OSMRegions = append(mf.OSMRegions, region)
		return WriteManifest(manifestPath, mf)
	})
}

// AddWikiPage appends a page while holding the manifest writer lock.
func AddWikiPage(path string, page WikiPage) error {
	return withManifestLock(path, func() error {
		manifest, err := LoadManifest(path)
		if err != nil {
			return err
		}
		for _, existing := range manifest.WikiPages {
			if existing.URL == page.URL {
				return fmt.Errorf("%q is already in your manifest", page.Name)
			}
		}
		manifest.WikiPages = append(manifest.WikiPages, page)
		return WriteManifest(path, manifest)
	})
}
