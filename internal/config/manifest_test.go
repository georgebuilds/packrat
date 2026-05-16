package config

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// sampleManifest returns a manifest populated with a representative entry of
// every collection type so the round-trip test exercises each TOML table.
func sampleManifest(storageBase string) *Manifest {
	return &Manifest{
		Settings: Settings{StorageBase: storageBase},
		Repos: []Repo{
			{URL: "https://github.com/foo/bar", Branches: []string{"main", "dev"}, LFS: true, Enabled: true},
			{URL: "https://github.com/baz/qux", Enabled: false, ResolveDeps: true, DependencyPlugins: []string{"plug-a"}},
		},
		Snapshots: []Snapshot{
			{URL: "ipfs://QmYwAPJzv5CZsnA625s3Xf2nemtYgPpHdWEz79ojWnPbdG", Name: "example", Enabled: true},
		},
		WikiPages: []WikiPage{
			{URL: "https://en.wikipedia.org/wiki/Go_(programming_language)", Name: "Go", Enabled: true, Depth: 1},
			{URL: "https://en.wikipedia.org/wiki/SQLite", Name: "SQLite", Enabled: false},
		},
		Feeds: []Feed{
			{URL: "https://example.com/feed.xml", Name: "Example", Type: "rss", Enabled: true},
		},
		OSMRegions: []OSMRegion{
			{Name: "berlin", Source: "geofabrik", Enabled: true},
			{Name: "custom-bbox", Source: "custom", MinLat: 1.5, MinLng: 2.5, MaxLat: 3.5, MaxLng: 4.5, Enabled: false},
		},
		HFModels: []HFModel{
			{Owner: "openai-community", Name: "gpt2", Enabled: true},
			{Owner: "meta-llama", Name: "Llama-3.2-1B", Revision: "main", Enabled: false},
		},
	}
}

func TestManifestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packrat.toml")
	orig := sampleManifest(filepath.Join(dir, "data"))

	if err := WriteManifest(path, orig); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}

	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}

	if loaded.Settings.StorageBase != orig.Settings.StorageBase {
		t.Errorf("StorageBase: got %q, want %q", loaded.Settings.StorageBase, orig.Settings.StorageBase)
	}

	if len(loaded.Repos) != len(orig.Repos) {
		t.Fatalf("Repos length: got %d, want %d", len(loaded.Repos), len(orig.Repos))
	}
	for i, want := range orig.Repos {
		got := loaded.Repos[i]
		if got.URL != want.URL || got.LFS != want.LFS || got.Enabled != want.Enabled || got.ResolveDeps != want.ResolveDeps {
			t.Errorf("Repos[%d]: got %+v, want %+v", i, got, want)
		}
		if !equalStrings(got.Branches, want.Branches) {
			t.Errorf("Repos[%d].Branches: got %v, want %v", i, got.Branches, want.Branches)
		}
		if !equalStrings(got.DependencyPlugins, want.DependencyPlugins) {
			t.Errorf("Repos[%d].DependencyPlugins: got %v, want %v", i, got.DependencyPlugins, want.DependencyPlugins)
		}
	}

	if len(loaded.Snapshots) != len(orig.Snapshots) {
		t.Fatalf("Snapshots length: got %d, want %d", len(loaded.Snapshots), len(orig.Snapshots))
	}
	for i, want := range orig.Snapshots {
		if loaded.Snapshots[i] != want {
			t.Errorf("Snapshots[%d]: got %+v, want %+v", i, loaded.Snapshots[i], want)
		}
	}

	if len(loaded.WikiPages) != len(orig.WikiPages) {
		t.Fatalf("WikiPages length: got %d, want %d", len(loaded.WikiPages), len(orig.WikiPages))
	}
	for i, want := range orig.WikiPages {
		if loaded.WikiPages[i] != want {
			t.Errorf("WikiPages[%d]: got %+v, want %+v", i, loaded.WikiPages[i], want)
		}
	}

	if len(loaded.Feeds) != len(orig.Feeds) {
		t.Fatalf("Feeds length: got %d, want %d", len(loaded.Feeds), len(orig.Feeds))
	}
	for i, want := range orig.Feeds {
		if loaded.Feeds[i] != want {
			t.Errorf("Feeds[%d]: got %+v, want %+v", i, loaded.Feeds[i], want)
		}
	}

	if len(loaded.OSMRegions) != len(orig.OSMRegions) {
		t.Fatalf("OSMRegions length: got %d, want %d", len(loaded.OSMRegions), len(orig.OSMRegions))
	}
	for i, want := range orig.OSMRegions {
		if loaded.OSMRegions[i] != want {
			t.Errorf("OSMRegions[%d]: got %+v, want %+v", i, loaded.OSMRegions[i], want)
		}
	}

	if len(loaded.HFModels) != len(orig.HFModels) {
		t.Fatalf("HFModels length: got %d, want %d", len(loaded.HFModels), len(orig.HFModels))
	}
	for i, want := range orig.HFModels {
		if loaded.HFModels[i] != want {
			t.Errorf("HFModels[%d]: got %+v, want %+v", i, loaded.HFModels[i], want)
		}
	}
}

// TestAddHFModel exercises the validation, duplicate guard, and toggle helper
// for HuggingFace model manifest entries.
func TestAddHFModel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packrat.toml")

	base := &Manifest{Settings: Settings{StorageBase: filepath.Join(dir, "data")}}
	if err := WriteManifest(path, base); err != nil {
		t.Fatalf("seed WriteManifest: %v", err)
	}

	good := HFModel{Owner: "openai-community", Name: "gpt2", Enabled: true}
	if err := AddHFModel(path, good); err != nil {
		t.Fatalf("AddHFModel(good): %v", err)
	}

	if err := AddHFModel(path, good); err == nil {
		t.Errorf("AddHFModel duplicate: want error, got nil")
	}

	bad := []HFModel{
		{Owner: "", Name: "gpt2"},
		{Owner: "owner", Name: ""},
		{Owner: "../etc", Name: "passwd"},
		{Owner: "good", Name: "with/slash"},
		{Owner: "trailing ", Name: "ok"},
		{Owner: ".hidden", Name: "x"},
	}
	for _, m := range bad {
		if err := AddHFModel(path, m); err == nil {
			t.Errorf("AddHFModel(%+v): want validation error, got nil", m)
		}
	}

	if err := ToggleHFModel(path, "openai-community", "gpt2"); err != nil {
		t.Fatalf("ToggleHFModel: %v", err)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if len(loaded.HFModels) != 1 || loaded.HFModels[0].Enabled {
		t.Errorf("ToggleHFModel did not flip enabled: %+v", loaded.HFModels)
	}

	if err := ToggleHFModel(path, "no", "such"); err == nil {
		t.Errorf("ToggleHFModel(missing): want error, got nil")
	}
}

// TestWriteManifestAtomic verifies that WriteManifest cleans up its sibling
// temp file on the happy path and that an overwrite produces a single
// well-formed file (no partially-written remnants).
func TestWriteManifestAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packrat.toml")

	first := sampleManifest(filepath.Join(dir, "data1"))
	if err := WriteManifest(path, first); err != nil {
		t.Fatalf("first WriteManifest: %v", err)
	}

	second := sampleManifest(filepath.Join(dir, "data2"))
	second.Repos = append(second.Repos, Repo{URL: "https://github.com/new/repo", Enabled: true})
	if err := WriteManifest(path, second); err != nil {
		t.Fatalf("second WriteManifest: %v", err)
	}

	// No stray temp files should remain in the directory.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		name := e.Name()
		if name == filepath.Base(path) {
			continue
		}
		if strings.Contains(name, ".tmp") {
			t.Errorf("leftover temp file in dir: %q", name)
		}
	}

	// The final file should reflect the second write, not the first.
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if loaded.Settings.StorageBase != second.Settings.StorageBase {
		t.Errorf("StorageBase: got %q, want %q", loaded.Settings.StorageBase, second.Settings.StorageBase)
	}
	if len(loaded.Repos) != len(second.Repos) {
		t.Errorf("Repos length: got %d, want %d", len(loaded.Repos), len(second.Repos))
	}
}

// TestAddRepoConcurrent runs two AddRepo calls in parallel on the same
// manifest and verifies the lockfile prevents a lost-update — both repos
// must be present in the final manifest.
func TestAddRepoConcurrent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packrat.toml")

	// Seed an empty manifest so AddRepo's "manifest not found" branch isn't
	// what we're testing here.
	base := &Manifest{Settings: Settings{StorageBase: filepath.Join(dir, "data")}}
	if err := WriteManifest(path, base); err != nil {
		t.Fatalf("seed WriteManifest: %v", err)
	}

	repoA := Repo{URL: "https://github.com/alpha/one", Enabled: true}
	repoB := Repo{URL: "https://github.com/beta/two", Enabled: true}

	var wg sync.WaitGroup
	wg.Add(2)
	errs := make(chan error, 2)

	go func() {
		defer wg.Done()
		if err := AddRepo(path, repoA); err != nil {
			errs <- err
		}
	}()
	go func() {
		defer wg.Done()
		if err := AddRepo(path, repoB); err != nil {
			errs <- err
		}
	}()
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("AddRepo error: %v", err)
	}

	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("LoadManifest after concurrent AddRepo: %v", err)
	}
	if len(loaded.Repos) != 2 {
		t.Fatalf("expected 2 repos after concurrent AddRepo, got %d: %+v", len(loaded.Repos), loaded.Repos)
	}
	gotURLs := map[string]bool{loaded.Repos[0].URL: true, loaded.Repos[1].URL: true}
	if !gotURLs[repoA.URL] || !gotURLs[repoB.URL] {
		t.Errorf("missing repo URLs in final manifest: got %v, want both %q and %q",
			loaded.Repos, repoA.URL, repoB.URL)
	}

	// The lockfile should be gone after the second AddRepo returns.
	if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
		t.Errorf("lockfile still present: stat err = %v", err)
	}
}

// TestAddRepoDuplicate verifies the existing-URL guard in AddRepo.
func TestAddRepoDuplicate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packrat.toml")

	base := &Manifest{
		Settings: Settings{StorageBase: filepath.Join(dir, "data")},
		Repos:    []Repo{{URL: "https://github.com/foo/bar", Enabled: true}},
	}
	if err := WriteManifest(path, base); err != nil {
		t.Fatalf("seed WriteManifest: %v", err)
	}

	err := AddRepo(path, Repo{URL: "https://github.com/foo/bar", Enabled: true})
	if err == nil {
		t.Fatalf("AddRepo with duplicate URL succeeded, want error")
	}
	if !strings.Contains(err.Error(), "already") {
		t.Errorf("error = %v, want it to indicate the repo is already present", err)
	}
}

// TestAddRepoMissingManifest covers the friendly-error branch for when the
// manifest file does not yet exist.
func TestAddRepoMissingManifest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nope.toml")

	err := AddRepo(path, Repo{URL: "https://github.com/foo/bar", Enabled: true})
	if err == nil {
		t.Fatalf("AddRepo against missing manifest succeeded, want error")
	}
}

// TestLoadManifestClampsWikiDepth checks that LoadManifest clamps out-of-range
// WikiPage.Depth values to [0, MaxWikiDepth] so callers can rely on the bound.
func TestLoadManifestClampsWikiDepth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packrat.toml")

	orig := &Manifest{
		Settings: Settings{StorageBase: filepath.Join(dir, "data")},
		WikiPages: []WikiPage{
			{URL: "https://en.wikipedia.org/wiki/A", Name: "A", Enabled: true, Depth: -5},
			{URL: "https://en.wikipedia.org/wiki/B", Name: "B", Enabled: true, Depth: 99},
			{URL: "https://en.wikipedia.org/wiki/C", Name: "C", Enabled: true, Depth: 2},
		},
	}
	if err := WriteManifest(path, orig); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}
	loaded, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	wantDepths := []int{0, MaxWikiDepth, 2}
	for i, want := range wantDepths {
		if loaded.WikiPages[i].Depth != want {
			t.Errorf("WikiPages[%d].Depth: got %d, want %d", i, loaded.WikiPages[i].Depth, want)
		}
	}
}

// TestLoadManifestMissing checks that loading a non-existent path returns the
// standard fs error (so os.IsNotExist works on it).
func TestLoadManifestMissing(t *testing.T) {
	dir := t.TempDir()
	_, err := LoadManifest(filepath.Join(dir, "does-not-exist.toml"))
	if err == nil {
		t.Fatal("LoadManifest on missing path returned nil error")
	}
	if !os.IsNotExist(err) {
		t.Errorf("LoadManifest error = %v, want a fs.ErrNotExist-compatible error", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
