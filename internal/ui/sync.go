package ui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/georgebuilds/packrat/internal/git"
	"github.com/georgebuilds/packrat/internal/ipfs"
	"github.com/georgebuilds/packrat/internal/rss"
	"github.com/georgebuilds/packrat/internal/wiki"
)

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
// syncCompleteMsg when all finish.
func startSync(manifestPath string) tea.Cmd {
	return func() tea.Msg {
		gitSum, gitErr := git.Sync(manifestPath)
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
