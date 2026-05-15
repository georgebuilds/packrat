// Package cli provides small shared helpers for the cmd/* binaries:
// human byte formatting, manifest-path lookup, banner printing, fatal-
// error handling, and a couple of presentation helpers (label, bucket
// counter) that the per-source CLIs were duplicating.
//
// Keeping these here stops the cmd/* skeletons from drifting (notably,
// formatBytes had three subtly different implementations before
// consolidation, and the manifest path was reconstructed by hand in
// five places).
package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/georgebuilds/packrat/internal/config"
)

// FormatBytes turns a byte count into a human-readable string using
// 1024-base units (B, KB, MB, GB, TB, PB, EB) with two decimals for
// any non-byte unit (e.g. 1536 -> "1.50 KB"). Negative inputs are
// formatted as "-<positive>". Use this everywhere; older per-binary
// copies disagreed on decimal count and unit progression.
func FormatBytes(n int64) string {
	if n < 0 {
		return "-" + FormatBytes(-n)
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for x := n / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	// "KMGTPE" covers up to EB, which is more than enough for int64.
	return fmt.Sprintf("%.2f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

// ManifestPath returns the default manifest path
// (config.DefaultManifestPath). Provided so cmd/* binaries don't all
// re-derive ~/.packrat/packrat.toml by hand.
func ManifestPath() (string, error) {
	return config.DefaultManifestPath()
}

// PrintHeader writes the standard per-source banner used by the
// packrat-* CLIs: the title followed by a 40-rune divider rule.
func PrintHeader(w io.Writer, title string) {
	fmt.Fprintln(w, title)
	fmt.Fprintln(w, strings.Repeat("─", 40))
}

// FailOnError exits the process with status 1 after writing a
// formatted error message to stderr, if err is non-nil. The format
// string should describe the operation that failed; the underlying
// error and a trailing newline are appended automatically.
func FailOnError(err error, format string, args ...any) {
	if err == nil {
		return
	}
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintf(os.Stderr, "%s: %v\n", msg, err)
	os.Exit(1)
}

// Label formats a "Name (URL)" pair for sync output, falling back to
// just the URL when name is empty. This matches the pattern that
// packrat-ipfs, packrat-rss, and packrat-wiki were each implementing
// independently.
func Label(name, url string) string {
	if name != "" {
		return fmt.Sprintf("%s (%s)", name, url)
	}
	return url
}

// Counter tallies named buckets (e.g. "downloaded", "skipped",
// "failed") for sync summaries. The zero value is ready to use; call
// Inc as results come in and Get when printing the summary line.
type Counter struct {
	counts map[string]int
}

// Inc increments the count for bucket by one.
func (c *Counter) Inc(bucket string) {
	if c.counts == nil {
		c.counts = make(map[string]int)
	}
	c.counts[bucket]++
}

// Get returns the count for bucket (0 if never incremented).
func (c *Counter) Get(bucket string) int {
	return c.counts[bucket]
}
