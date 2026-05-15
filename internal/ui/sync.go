package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/georgebuilds/packrat/internal/git"
	"github.com/georgebuilds/packrat/internal/ipfs"
	"github.com/georgebuilds/packrat/internal/rss"
	"github.com/georgebuilds/packrat/internal/wiki"
)

// maxOutputLines bounds the per-repo captured git output that the sync UI
// shows. Anything older than this is dropped from the head.
const maxOutputLines = 6

// syncCompleteMsg carries the results of a full sync run across all source types.
type syncCompleteMsg struct {
	gitSummary  *git.SyncSummary
	ipfsResults []ipfs.SyncResult
	wikiResults []wiki.SyncResult
	rssResults  []rss.SyncResult
	gitErr      error
	ipfsErr     error
	wikiErr     error
	rssErr      error
}

// startSync returns a Cmd that runs all sync operations and delivers a
// syncCompleteMsg when all finish. Git output is captured (not streamed to
// stdout/stderr) so the alt-screen TUI is not corrupted by raw progress.
func startSync(manifestPath string) tea.Cmd {
	return func() tea.Msg {
		gitSum, gitErr := git.SyncWithOpts(manifestPath, git.SyncOpts{})
		ipfsResults, ipfsErr := ipfs.Sync(manifestPath)
		wikiResults, wikiErr := wiki.Sync(manifestPath)
		rssResults, rssErr := rss.Sync(manifestPath)
		return syncCompleteMsg{
			gitSummary:  gitSum,
			ipfsResults: ipfsResults,
			wikiResults: wikiResults,
			rssResults:  rssResults,
			gitErr:      gitErr,
			ipfsErr:     ipfsErr,
			wikiErr:     wikiErr,
			rssErr:      rssErr,
		}
	}
}

// tailLines returns the last n non-empty lines of s, joined with newlines.
// Used to surface a digest of captured git output under each repo's status.
func tailLines(s string, n int) string {
	if s == "" || n <= 0 {
		return ""
	}
	lines := []string{}
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimRight(ln, "\r")
		if strings.TrimSpace(ln) == "" {
			continue
		}
		lines = append(lines, ln)
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func formatBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
