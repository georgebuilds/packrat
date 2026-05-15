package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/georgebuilds/packrat/internal/rss"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
	manifestPath := filepath.Join(home, ".packrat", "packrat.toml")

	fmt.Println("packrat-rss — RSS/Atom feed archival")
	fmt.Println(strings.Repeat("─", 40))

	results, err := rss.Sync(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}

	if len(results) == 0 {
		fmt.Println("No feeds found in manifest.")
		return
	}

	var synced, unchanged, skipped, failed int
	for _, r := range results {
		switch {
		case r.Error != nil:
			failed++
			fmt.Printf("  ✗  %s\n     %v\n", label(r), r.Error)
		case r.Action == "synced":
			synced++
			fmt.Printf("  ✓  %-55s  +%d items  %v\n", label(r), r.NewItems, r.Duration.Round(1e6))
		case r.Action == "unchanged":
			unchanged++
			fmt.Printf("  -  %s  (no new items)\n", label(r))
		default:
			skipped++
			fmt.Printf("  -  %s  (skipped)\n", label(r))
		}
	}

	fmt.Printf("\nDone: %d synced, %d unchanged, %d skipped, %d errors\n",
		synced, unchanged, skipped, failed)
	if failed > 0 {
		os.Exit(1)
	}
}

func label(r rss.SyncResult) string {
	if r.Name != "" {
		return fmt.Sprintf("%s (%s)", r.Name, r.FeedURL)
	}
	return r.FeedURL
}
