package git

import (
	"bytes"
	"fmt"
	"io"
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
// SyncOpts — control IO destination + behaviour
// ---------------------------------------------------------------------------

// SyncOpts controls where git's stdout/stderr are written and a few sync
// behaviours. The zero value is fully usable: nil writers default to
// io.Discard so a TUI caller can suppress output entirely.
type SyncOpts struct {
	// Stdout receives git's stdout. nil → io.Discard.
	Stdout io.Writer
	// Stderr receives git's stderr (where progress lines actually go). nil → io.Discard.
	Stderr io.Writer
	// LFS, when true, forces LFS fetches even if a per-repo flag is unset.
	// Currently informational; per-repo repo.LFS still controls the actual
	// behaviour and LFS auto-detection still runs.
	LFS bool
}

// resolveWriters fills nil writers with io.Discard and additionally tees
// everything into a buffer that callers can read back via SyncResult.Output.
func (o SyncOpts) resolveWriters(buf *bytes.Buffer) (io.Writer, io.Writer) {
	stdout := o.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := o.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	if buf != nil {
		stdout = io.MultiWriter(stdout, buf)
		stderr = io.MultiWriter(stderr, buf)
	}
	return stdout, stderr
}

// ---------------------------------------------------------------------------
// Per-repo result with timing
// ---------------------------------------------------------------------------

// SyncResult records what happened for one repo during a sync run.
type SyncResult struct {
	RepoURL  string
	Action   string // "cloned", "fetched", "skipped"
	Error    error
	Duration time.Duration
	// Output is the combined stdout+stderr captured from the git invocations
	// for this repo. UI callers can render it in a detail pane after sync
	// completes.
	Output string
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
// immediately after the clone. Output is streamed to the process's
// stdout/stderr — use CloneWithOpts for IO control.
//
// TODO(phase2): honour repo.Branches to track a subset of refs instead of
// using --mirror (which clones all refs).
func Clone(storageBase string, repo config.Repo) error {
	return CloneWithOpts(storageBase, repo, SyncOpts{Stdout: os.Stdout, Stderr: os.Stderr})
}

// CloneWithOpts is the IO-controllable variant of Clone. Output goes to
// opts.Stdout/opts.Stderr (nil → io.Discard).
func CloneWithOpts(storageBase string, repo config.Repo, opts SyncOpts) error {
	if len(repo.Branches) > 0 {
		// TODO(phase2): wire --single-branch + --branch and a fetch refspec
		// filter. Until then warn the user so they don't think it's silently
		// taking effect.
		_, stderr := opts.resolveWriters(nil)
		fmt.Fprintf(stderr,
			"warning: repo.branches is not yet honoured for %s; mirroring all refs\n",
			repo.URL)
	}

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
		_ = runGit(opts, "", "lfs", "install", "--skip-repo")
	}

	if err := runGit(opts, "", "clone", "--mirror", repo.URL, dest); err != nil {
		return &GitError{Op: "clone", RepoURL: repo.URL, Err: err}
	}

	if repo.LFS {
		if err := runGit(opts, dest, "lfs", "fetch", "--all"); err != nil {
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
// Output is streamed to the process's stdout/stderr — use FetchWithOpts for
// IO control.
func Fetch(mirrorPath string, repo config.Repo) error {
	return FetchWithOpts(mirrorPath, repo, SyncOpts{Stdout: os.Stdout, Stderr: os.Stderr})
}

// FetchWithOpts is the IO-controllable variant of Fetch. Output goes to
// opts.Stdout/opts.Stderr (nil → io.Discard).
func FetchWithOpts(mirrorPath string, repo config.Repo, opts SyncOpts) error {
	if _, err := os.Stat(mirrorPath); os.IsNotExist(err) {
		return &GitError{Op: "fetch", RepoURL: repo.URL,
			Err: fmt.Errorf("mirror does not exist at %s", mirrorPath)}
	}

	if err := runGit(opts, mirrorPath, "fetch", "--prune", "--all"); err != nil {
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
		if err := runGit(opts, mirrorPath, "lfs", "fetch", "--all"); err != nil {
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
//
// Output is streamed to the process's stdout/stderr; per-repo combined
// output is also captured into SyncResult.Output. Use SyncReposWithOpts
// for IO control.
func SyncRepos(storageBase string, repos []config.Repo) *SyncSummary {
	return SyncReposWithOpts(storageBase, repos, SyncOpts{Stdout: os.Stdout, Stderr: os.Stderr})
}

// SyncReposWithOpts is the IO-controllable variant of SyncRepos. Per-repo
// combined output is captured into each SyncResult.Output regardless of
// what opts.Stdout/opts.Stderr are.
func SyncReposWithOpts(storageBase string, repos []config.Repo, opts SyncOpts) *SyncSummary {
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

		// Capture this repo's combined output into a buffer that lives only
		// for the lifetime of this iteration, so it appears in the per-repo
		// SyncResult.Output and not in unrelated repos' results.
		var buf bytes.Buffer
		stdout, stderr := opts.resolveWriters(&buf)
		repoOpts := SyncOpts{Stdout: stdout, Stderr: stderr, LFS: opts.LFS}

		mirrorPath, err := storage.MirrorPath(storageBase, repo.URL)
		if err != nil {
			sum.Results = append(sum.Results, SyncResult{
				RepoURL:  repo.URL,
				Action:   "error",
				Error:    &GitError{Op: "path", RepoURL: repo.URL, Err: err},
				Duration: time.Since(start),
				Output:   buf.String(),
			})
			continue
		}

		_, statErr := os.Stat(mirrorPath)
		switch {
		case os.IsNotExist(statErr):
			err = CloneWithOpts(storageBase, repo, repoOpts)
			action := "cloned"
			if err != nil {
				action = "error"
			}
			sum.Results = append(sum.Results, SyncResult{
				RepoURL:  repo.URL,
				Action:   action,
				Error:    err,
				Duration: time.Since(start),
				Output:   buf.String(),
			})

		case statErr == nil:
			err = FetchWithOpts(mirrorPath, repo, repoOpts)
			action := "fetched"
			if err != nil {
				action = "error"
			}
			sum.Results = append(sum.Results, SyncResult{
				RepoURL:  repo.URL,
				Action:   action,
				Error:    err,
				Duration: time.Since(start),
				Output:   buf.String(),
			})

		default:
			sum.Results = append(sum.Results, SyncResult{
				RepoURL:  repo.URL,
				Action:   "error",
				Error:    &GitError{Op: "stat", RepoURL: repo.URL, Err: statErr},
				Duration: time.Since(start),
				Output:   buf.String(),
			})
		}
	}

	return sum
}

// Sync loads the manifest from manifestPath and syncs all enabled repos,
// preserving the historical CLI default of streaming git output to the
// process's stdout/stderr.
func Sync(manifestPath string) (*SyncSummary, error) {
	return SyncWithOpts(manifestPath, SyncOpts{Stdout: os.Stdout, Stderr: os.Stderr})
}

// SyncWithOpts is the IO-controllable variant of Sync. Pass SyncOpts{} (zero
// value) to suppress all output; the captured progress is still available on
// each SyncResult.Output for later display in a TUI pane.
func SyncWithOpts(manifestPath string, opts SyncOpts) (*SyncSummary, error) {
	m, err := config.LoadManifest(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("cannot load manifest %s: %w", manifestPath, err)
	}
	if m.Settings.StorageBase == "" {
		return nil, fmt.Errorf("manifest %s: settings.storage_base is not set", manifestPath)
	}
	return SyncReposWithOpts(m.Settings.StorageBase, m.Repos, opts), nil
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// runGit executes git with the given arguments. If dir is non-empty it is used
// as the working directory (equivalent to git -C <dir>). Output is streamed to
// opts.Stdout/opts.Stderr — never directly to os.Stdout/os.Stderr — so a TUI
// caller can suppress git's progress lines (which would otherwise corrupt the
// alt-screen frame).
//
// The returned error includes the git exit code; callers should wrap it in a
// GitError to add repo context.
func runGit(opts SyncOpts, dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	stdout, stderr := opts.resolveWriters(nil)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", strings.Join(args, " "), err)
	}
	return nil
}
