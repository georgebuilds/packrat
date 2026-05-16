// Package hf adds HuggingFace Hub model repositories as an archival source.
// HF model repos ARE plain git repositories at
// https://huggingface.co/{owner}/{name}, so all sync work is delegated to
// internal/git with LFS=true; this package only handles manifest projection,
// optional Hub size estimation, and result mapping back into the source-typed
// shape consumed by the TUI sync screen.
package hf

import (
	"fmt"
	"os"
	"time"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/git"
)

// SyncResult mirrors git.SyncResult shape so the UI's existing
// renderSyncSection/template can consume HF results uniformly with the other
// source types.
type SyncResult struct {
	Model    config.HFModel
	Action   string // "cloned", "fetched", "skipped", "error"
	Error    error
	Duration time.Duration
	Output   string // captured git output
	// SizeBytes is left at 0 by Sync — it is reserved for callers that have
	// already projected the model's size via the Tree API and want to display
	// an estimate alongside the sync result.
	SizeBytes int64
}

// Sync loads the manifest from manifestPath, projects enabled HFModels into
// git.Repo entries with LFS=true, runs the standard git sync pipeline, and
// maps the per-repo git results back to per-model SyncResult entries.
//
// Output is streamed to the process's stdout/stderr — use SyncWithOpts for IO
// control (the TUI passes git.SyncOpts{} to suppress all output and read the
// captured per-result Output strings instead).
func Sync(manifestPath string) ([]SyncResult, error) {
	return SyncWithOpts(manifestPath, git.SyncOpts{Stdout: os.Stdout, Stderr: os.Stderr})
}

// SyncWithOpts is the IO-controllable variant of Sync.
func SyncWithOpts(manifestPath string, opts git.SyncOpts) ([]SyncResult, error) {
	mf, err := config.LoadManifest(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("cannot load manifest %s: %w", manifestPath, err)
	}
	if mf.Settings.StorageBase == "" {
		return nil, fmt.Errorf("manifest %s: settings.storage_base is not set", manifestPath)
	}

	if len(mf.HFModels) == 0 {
		return nil, nil
	}

	// Build a parallel slice of git.Repo + the originating HFModel so we can
	// map results back by URL after SyncRepos returns. We mirror enabled state
	// exactly (disabled models pass through and surface as "skipped" in git's
	// own pipeline, keeping the per-source result count predictable).
	repos := make([]config.Repo, 0, len(mf.HFModels))
	byURL := make(map[string]config.HFModel, len(mf.HFModels))
	for _, m := range mf.HFModels {
		u := m.URL()
		repos = append(repos, config.Repo{
			URL:     u,
			LFS:     true,
			Enabled: m.Enabled,
		})
		byURL[u] = m
	}

	summary := git.SyncReposWithOpts(mf.Settings.StorageBase, repos, opts)
	out := make([]SyncResult, 0, len(summary.Results))
	for _, r := range summary.Results {
		out = append(out, SyncResult{
			Model:    byURL[r.RepoURL],
			Action:   r.Action,
			Error:    r.Error,
			Duration: r.Duration,
			Output:   r.Output,
		})
	}
	return out, nil
}
