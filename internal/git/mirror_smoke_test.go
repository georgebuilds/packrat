package git_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/git"
	"github.com/georgebuilds/packrat/internal/storage"
)

// TestCloneAndFetch is a live integration test that clones a small real repo
// and then fetches it. Run manually with: go test ./internal/git/ -run TestCloneAndFetch -v
// Requires network access and git in PATH.
func TestCloneAndFetch(t *testing.T) {
	if os.Getenv("PACKRAT_INTEGRATION") == "" {
		t.Skip("set PACKRAT_INTEGRATION=1 to run live network tests")
	}

	base := t.TempDir()
	repo := config.Repo{
		URL:     "https://github.com/BurntSushi/toml",
		Enabled: true,
		LFS:     false,
	}

	dest, err := storage.MirrorPath(base, repo.URL)
	if err != nil {
		t.Fatalf("MirrorPath: %v", err)
	}

	t.Logf("cloning to %s", dest)
	if err := git.Clone(base, repo); err != nil {
		t.Fatalf("Clone: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dest, "HEAD")); err != nil {
		t.Fatalf("expected HEAD in mirror at %s: %v", dest, err)
	}

	t.Log("fetch (should be a no-op)")
	if err := git.Fetch(dest, repo); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
}

// TestSyncRepos_DisabledSkipped verifies that disabled repos are recorded as
// "skipped" and never cloned or fetched.
func TestSyncRepos_DisabledSkipped(t *testing.T) {
	base := t.TempDir()
	repos := []config.Repo{
		{URL: "https://github.com/example/never-cloned", Enabled: false},
	}

	sum := git.SyncRepos(base, repos)
	if got := len(sum.Skipped()); got != 1 {
		t.Fatalf("expected 1 skipped, got %d", got)
	}
	if len(sum.Cloned()) != 0 || len(sum.Fetched()) != 0 {
		t.Fatal("disabled repo should not be cloned or fetched")
	}
}

// TestSyncRepos_BadURL verifies that an unparseable URL produces an error
// result rather than a panic.
func TestSyncRepos_BadURL(t *testing.T) {
	base := t.TempDir()
	repos := []config.Repo{
		{URL: "://bad-url", Enabled: true},
	}

	sum := git.SyncRepos(base, repos)
	failed := sum.Failed()
	if len(failed) != 1 {
		t.Fatalf("expected 1 error, got %d", len(failed))
	}
	if failed[0].RepoURL != "://bad-url" {
		t.Fatalf("unexpected error URL: %s", failed[0].RepoURL)
	}
}
