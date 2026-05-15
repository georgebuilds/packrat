package git

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/storage"
)

// ---------------------------------------------------------------------------
// Structured error type
// ---------------------------------------------------------------------------

// GitError records a failure for a specific repo and operation so the TUI
// can display it with full context rather than a bare error string.
type GitError struct {
	Op      string // "clone" | "fetch" | "lfs-fetch" | "lfs-install"
	RepoURL string
	Err     error
}

func (e *GitError) Error() string {
	return fmt.Sprintf("git %s failed for %s: %v", e.Op, e.RepoURL, e.Err)
}

func (e *GitError) Unwrap() error { return e.Err }

// ---------------------------------------------------------------------------
// Per-repo result with timing
// ---------------------------------------------------------------------------

// SyncResult records what happened for one repo during a sync run.
type SyncResult struct {
	RepoURL  string
	Action   string // "cloned", "fetched", "skipped"
	Error    error
	Duration time.Duration
}

// ---------------------------------------------------------------------------
// Sync summary
// ---------------------------------------------------------------------------

// SyncSummary wraps the flat result slice with convenience accessors.
type SyncSummary struct {
	Results []SyncResult
}

func (s *SyncSummary) HasErrors() bool {
	for _, r := range s.Results {
		if r.Error != nil {
			return true
		}
	}
	return false
}

func (s *SyncSummary) TotalProcessed() int { return len(s.Results) }

func (s *SyncSummary) Cloned() []SyncResult  { return s.byAction("cloned") }
func (s *SyncSummary) Fetched() []SyncResult { return s.byAction("fetched") }
func (s *SyncSummary) Skipped() []SyncResult { return s.byAction("skipped") }

func (s *SyncSummary) Failed() []SyncResult {
	var out []SyncResult
	for _, r := range s.Results {
		if r.Error != nil {
			out = append(out, r)
		}
	}
	return out
}

func (s *SyncSummary) byAction(action string) []SyncResult {
	var out []SyncResult
	for _, r := range s.Results {
		if r.Action == action && r.Error == nil {
			out = append(out, r)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Clone
// ---------------------------------------------------------------------------

// Clone creates a bare mirror of repo at the path determined by
// storage.MirrorPath. If repo.LFS is true, LFS objects are fetched
// immediately after the clone.
//
// TODO(phase2): honour repo.Branches to track a subset of refs instead of
// using --mirror (which clones all refs).
func Clone(storageBase string, repo config.Repo) error {
	dest, err := storage.MirrorPath(storageBase, repo.URL)
	if err != nil {
		return &GitError{Op: "clone", RepoURL: repo.URL, Err: err}
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return &GitError{Op: "clone", RepoURL: repo.URL,
			Err: fmt.Errorf("cannot create mirror parent dir: %w", err)}
	}

	if repo.LFS {
		// --skip-repo skips local hook installation; fine for bare mirrors.
		// Ignore the error — the command is idempotent and may fail only when
		// already installed, which is harmless.
		_ = runGit("", "lfs", "install", "--skip-repo")
	}

	if err := runGit("", "clone", "--mirror", repo.URL, dest); err != nil {
		return &GitError{Op: "clone", RepoURL: repo.URL, Err: err}
	}

	if repo.LFS {
		if err := runGit(dest, "lfs", "fetch", "--all"); err != nil {
			return &GitError{Op: "lfs-fetch", RepoURL: repo.URL, Err: err}
		}
	}

	return nil
}

// ---------------------------------------------------------------------------
// Fetch
// ---------------------------------------------------------------------------

// Fetch updates an existing bare mirror, pruning stale refs from all remotes.
// LFS objects are fetched if repo.LFS is true OR if the mirror already
// contains an lfs/ directory (auto-detect added LFS after initial clone).
func Fetch(mirrorPath string, repo config.Repo) error {
	if _, err := os.Stat(mirrorPath); os.IsNotExist(err) {
		return &GitError{Op: "fetch", RepoURL: repo.URL,
			Err: fmt.Errorf("mirror does not exist at %s", mirrorPath)}
	}

	if err := runGit(mirrorPath, "fetch", "--prune", "--all"); err != nil {
		return &GitError{Op: "fetch", RepoURL: repo.URL, Err: err}
	}

	// Auto-detect LFS: bare mirrors store objects under {mirror}/lfs/.
	hasLFS := repo.LFS
	if !hasLFS {
		if _, err := os.Stat(filepath.Join(mirrorPath, "lfs")); err == nil {
			hasLFS = true
		}
	}

	if hasLFS {
		if err := runGit(mirrorPath, "lfs", "fetch", "--all"); err != nil {
			return &GitError{Op: "lfs-fetch", RepoURL: repo.URL, Err: err}
		}
	}

	return nil
}

// ---------------------------------------------------------------------------
// Sync
// ---------------------------------------------------------------------------

// SyncRepos iterates repos and clones or fetches each enabled one. It is
// intentionally sequential so git credential helpers and SSH agents aren't
// raced. All per-repo failures are collected in the returned SyncSummary;
// the function never returns a top-level error.
func SyncRepos(storageBase string, repos []config.Repo) *SyncSummary {
	sum := &SyncSummary{}

	for _, repo := range repos {
		start := time.Now()

		if !repo.Enabled {
			sum.Results = append(sum.Results, SyncResult{
				RepoURL:  repo.URL,
				Action:   "skipped",
				Duration: time.Since(start),
			})
			continue
		}

		mirrorPath, err := storage.MirrorPath(storageBase, repo.URL)
		if err != nil {
			sum.Results = append(sum.Results, SyncResult{
				RepoURL:  repo.URL,
				Action:   "error",
				Error:    &GitError{Op: "path", RepoURL: repo.URL, Err: err},
				Duration: time.Since(start),
			})
			continue
		}

		_, statErr := os.Stat(mirrorPath)
		switch {
		case os.IsNotExist(statErr):
			err = Clone(storageBase, repo)
			action := "cloned"
			if err != nil {
				action = "error"
			}
			sum.Results = append(sum.Results, SyncResult{
				RepoURL:  repo.URL,
				Action:   action,
				Error:    err,
				Duration: time.Since(start),
			})

		case statErr == nil:
			err = Fetch(mirrorPath, repo)
			action := "fetched"
			if err != nil {
				action = "error"
			}
			sum.Results = append(sum.Results, SyncResult{
				RepoURL:  repo.URL,
				Action:   action,
				Error:    err,
				Duration: time.Since(start),
			})

		default:
			sum.Results = append(sum.Results, SyncResult{
				RepoURL:  repo.URL,
				Action:   "error",
				Error:    &GitError{Op: "stat", RepoURL: repo.URL, Err: statErr},
				Duration: time.Since(start),
			})
		}
	}

	return sum
}

// Sync loads the manifest from manifestPath and syncs all enabled repos.
func Sync(manifestPath string) (*SyncSummary, error) {
	m, err := config.LoadManifest(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("cannot load manifest %s: %w", manifestPath, err)
	}
	if m.Settings.StorageBase == "" {
		return nil, fmt.Errorf("manifest %s: settings.storage_base is not set", manifestPath)
	}
	return SyncRepos(m.Settings.StorageBase, m.Repos), nil
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// runGit executes git with the given arguments. If dir is non-empty it is used
// as the working directory (equivalent to git -C <dir>). Output is streamed to
// the caller's stdout/stderr so long-running clones show live progress.
//
// The returned error includes the git exit code; callers should wrap it in a
// GitError to add repo context.
func runGit(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", strings.Join(args, " "), err)
	}
	return nil
}
