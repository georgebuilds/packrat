package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/georgebuilds/packrat/internal/git"
	"github.com/georgebuilds/packrat/internal/hf"
	"github.com/georgebuilds/packrat/internal/ipfs"
	"github.com/georgebuilds/packrat/internal/osm"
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
	osmResults  []osm.DownloadResult
	hfResults   []hf.SyncResult
	gitErr      error
	ipfsErr     error
	wikiErr     error
	rssErr      error
	osmErr      error
	hfErr       error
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
		osmResults, osmErr := osm.Sync(manifestPath)
		hfResults, hfErr := hf.SyncWithOpts(manifestPath, git.SyncOpts{})
		return syncCompleteMsg{
			gitSummary:  gitSum,
			ipfsResults: ipfsResults,
			wikiResults: wikiResults,
			rssResults:  rssResults,
			osmResults:  osmResults,
			hfResults:   hfResults,
			gitErr:      gitErr,
			ipfsErr:     ipfsErr,
			wikiErr:     wikiErr,
			rssErr:      rssErr,
			osmErr:      osmErr,
			hfErr:       hfErr,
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

// ---------------------------------------------------------------------------
// Generic per-section template
// ---------------------------------------------------------------------------

// syncRow is the template-friendly representation of one sync result row.
// All source-specific result types are projected into this shape before
// rendering so renderSyncSection can stay generic.
type syncRow struct {
	Name   string // primary label, will be tail-truncated to fit
	Detail string // right-side text, e.g. "fetched 1.2s" or "skipped"
	Action string // "ok" | "skipped" | "error" — drives the icon column
	Output string // optional captured-output tail (git uses this)
}

// renderSyncSection renders one source-type panel: title, per-row icon +
// truncated name + detail, and a counters footer. rows may be empty, in
// which case footer surfaces the "nothing configured" message instead.
//
// title and emoji are the section header. err, when non-nil, replaces the
// row list with a single error line. footer is the summary counters string
// (e.g. "3 fetched, 0 errors") and is appended below the rows when non-empty.
func renderSyncSection(title, emoji string, rows []syncRow, err error, contentW int, emptyMsg, footer string) []string {
	header := styleFieldLabel.Render("  " + emoji + " " + title)

	if err != nil {
		return []string{
			header,
			styleError.Render("  ✗ " + err.Error()),
		}
	}

	if len(rows) == 0 {
		return []string{
			header,
			styleDim.Render("  " + emptyMsg),
		}
	}

	out := []string{header}
	nameW := contentW/2 - 4
	if nameW < 15 {
		nameW = 15
	}

	for _, r := range rows {
		// Tail-truncate the label uniformly. (The previous IPFS branch did
		// middle truncation on the URL fallback; we keep tail truncation
		// across all sections for consistency now that names are populated
		// for every source type.)
		name := truncRunes(r.Name, nameW)
		renderedName := styleNormal.Render(name)
		pad := nameW - lipgloss.Width(renderedName) + 2
		if pad < 1 {
			pad = 1
		}

		var icon, detail string
		switch r.Action {
		case "error":
			icon = styleError.Render("  ✗ ")
			detail = styleError.Render(r.Detail)
		case "ok":
			icon = styleSuccess.Render("  ✓ ")
			detail = styleDim.Render(r.Detail)
		default: // "skipped" and any unknown action
			icon = styleDim.Render("  - ")
			detail = styleDim.Render(r.Detail)
		}
		out = append(out, icon+renderedName+strings.Repeat(" ", pad)+detail)

		if r.Output != "" {
			if tail := tailLines(r.Output, maxOutputLines); tail != "" {
				for _, ln := range strings.Split(tail, "\n") {
					out = append(out, styleDim.Render("      "+ln))
				}
			}
		}
	}

	if footer != "" {
		out = append(out, "", styleDim.Render("  "+footer))
	}
	return out
}

// ---------------------------------------------------------------------------
// Per-source result projection
// ---------------------------------------------------------------------------

func gitRows(s *git.SyncSummary) []syncRow {
	if s == nil {
		return nil
	}
	rows := make([]syncRow, 0, len(s.Results))
	for _, r := range s.Results {
		row := syncRow{
			Name:   repoDisplayName(r.RepoURL),
			Output: r.Output,
		}
		switch {
		case r.Error != nil:
			row.Action = "error"
			row.Detail = r.Error.Error()
		case r.Action == "cloned":
			row.Action = "ok"
			row.Detail = fmt.Sprintf("cloned   %v", r.Duration.Round(1e6))
		case r.Action == "fetched":
			row.Action = "ok"
			row.Detail = fmt.Sprintf("fetched  %v", r.Duration.Round(1e6))
		default:
			row.Action = "skipped"
			row.Detail = "skipped"
		}
		rows = append(rows, row)
	}
	return rows
}

func gitFooter(s *git.SyncSummary) string {
	if s == nil || len(s.Results) == 0 {
		return ""
	}
	return fmt.Sprintf("%d cloned, %d fetched, %d skipped, %d errors",
		len(s.Cloned()), len(s.Fetched()), len(s.Skipped()), len(s.Failed()))
}

func ipfsRows(rs []ipfs.SyncResult) []syncRow {
	if len(rs) == 0 {
		return nil
	}
	rows := make([]syncRow, 0, len(rs))
	for _, r := range rs {
		row := syncRow{}
		row.Name = r.Name
		if row.Name == "" {
			row.Name = r.SnapshotURL
		}
		switch {
		case r.Error != nil:
			row.Action = "error"
			row.Detail = r.Error.Error()
		case r.Action == "downloaded":
			row.Action = "ok"
			row.Detail = fmt.Sprintf("%s  %v", formatBytes(r.Size), r.Duration.Round(1e6))
		default:
			row.Action = "skipped"
			row.Detail = "cached"
		}
		rows = append(rows, row)
	}
	return rows
}

func ipfsFooter(rs []ipfs.SyncResult) string {
	if len(rs) == 0 {
		return ""
	}
	var dl, sk, er int
	for _, r := range rs {
		switch {
		case r.Error != nil:
			er++
		case r.Action == "downloaded":
			dl++
		default:
			sk++
		}
	}
	return fmt.Sprintf("%d downloaded, %d cached, %d errors", dl, sk, er)
}

func wikiRows(rs []wiki.SyncResult) []syncRow {
	if len(rs) == 0 {
		return nil
	}
	rows := make([]syncRow, 0, len(rs))
	for _, r := range rs {
		row := syncRow{}
		row.Name = r.Name
		if row.Name == "" {
			row.Name = r.PageURL
		}
		switch {
		case r.Error != nil:
			row.Action = "error"
			row.Detail = r.Error.Error()
		case r.Action == "archived":
			row.Action = "ok"
			row.Detail = fmt.Sprintf("%s  %v", formatBytes(r.Size), r.Duration.Round(1e6))
		case r.Action == "unchanged":
			row.Action = "skipped"
			row.Detail = "unchanged"
		default:
			row.Action = "skipped"
			row.Detail = "skipped"
		}
		rows = append(rows, row)
	}
	return rows
}

func wikiFooter(rs []wiki.SyncResult) string {
	if len(rs) == 0 {
		return ""
	}
	var ar, un, sk, er int
	for _, r := range rs {
		switch {
		case r.Error != nil:
			er++
		case r.Action == "archived":
			ar++
		case r.Action == "unchanged":
			un++
		default:
			sk++
		}
	}
	return fmt.Sprintf("%d archived, %d unchanged, %d skipped, %d errors", ar, un, sk, er)
}

func rssRows(rs []rss.SyncResult) []syncRow {
	if len(rs) == 0 {
		return nil
	}
	rows := make([]syncRow, 0, len(rs))
	for _, r := range rs {
		row := syncRow{}
		row.Name = r.Name
		if row.Name == "" {
			row.Name = r.FeedURL
		}
		switch {
		case r.Error != nil:
			row.Action = "error"
			row.Detail = r.Error.Error()
		case r.Action == "synced":
			row.Action = "ok"
			row.Detail = fmt.Sprintf("+%d items  %v", r.NewItems, r.Duration.Round(1e6))
		case r.Action == "unchanged":
			row.Action = "skipped"
			row.Detail = "unchanged"
		default:
			row.Action = "skipped"
			row.Detail = "skipped"
		}
		rows = append(rows, row)
	}
	return rows
}

func rssFooter(rs []rss.SyncResult) string {
	if len(rs) == 0 {
		return ""
	}
	var sy, un, sk, er int
	for _, r := range rs {
		switch {
		case r.Error != nil:
			er++
		case r.Action == "synced":
			sy++
		case r.Action == "unchanged":
			un++
		default:
			sk++
		}
	}
	return fmt.Sprintf("%d synced, %d unchanged, %d skipped, %d errors", sy, un, sk, er)
}

func osmRows(rs []osm.DownloadResult) []syncRow {
	if len(rs) == 0 {
		return nil
	}
	rows := make([]syncRow, 0, len(rs))
	for _, r := range rs {
		row := syncRow{Name: r.Region.Name}
		switch {
		case r.Error != nil:
			row.Action = "error"
			row.Detail = r.Error.Error()
		case r.Action == "downloaded":
			row.Action = "ok"
			row.Detail = fmt.Sprintf("%s  %v", formatBytes(r.BytesWritten), r.Duration.Round(1e6))
		case r.Action == "up-to-date":
			row.Action = "skipped"
			row.Detail = "up-to-date"
		default:
			row.Action = "skipped"
			row.Detail = "skipped"
		}
		rows = append(rows, row)
	}
	return rows
}

func hfRows(rs []hf.SyncResult) []syncRow {
	if len(rs) == 0 {
		return nil
	}
	rows := make([]syncRow, 0, len(rs))
	for _, r := range rs {
		row := syncRow{
			Name:   r.Model.DisplayName(),
			Output: r.Output,
		}
		switch {
		case r.Error != nil:
			row.Action = "error"
			row.Detail = r.Error.Error()
		case r.Action == "cloned":
			row.Action = "ok"
			row.Detail = fmt.Sprintf("cloned   %v", r.Duration.Round(1e6))
		case r.Action == "fetched":
			row.Action = "ok"
			row.Detail = fmt.Sprintf("fetched  %v", r.Duration.Round(1e6))
		default:
			row.Action = "skipped"
			row.Detail = "skipped"
		}
		rows = append(rows, row)
	}
	return rows
}

func hfFooter(rs []hf.SyncResult) string {
	if len(rs) == 0 {
		return ""
	}
	var cl, fe, sk, er int
	for _, r := range rs {
		switch {
		case r.Error != nil:
			er++
		case r.Action == "cloned":
			cl++
		case r.Action == "fetched":
			fe++
		default:
			sk++
		}
	}
	return fmt.Sprintf("%d cloned, %d fetched, %d skipped, %d errors", cl, fe, sk, er)
}

func osmFooter(rs []osm.DownloadResult) string {
	if len(rs) == 0 {
		return ""
	}
	var dl, ut, sk, er int
	for _, r := range rs {
		switch {
		case r.Error != nil:
			er++
		case r.Action == "downloaded":
			dl++
		case r.Action == "up-to-date":
			ut++
		default:
			sk++
		}
	}
	return fmt.Sprintf("%d downloaded, %d up-to-date, %d skipped, %d errors", dl, ut, sk, er)
}
