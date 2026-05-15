package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/georgebuilds/packrat/internal/ipfs"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
	manifestPath := filepath.Join(home, ".packrat", "packrat.toml")

	fmt.Println("packrat-ipfs — IPFS snapshot sync")
	fmt.Println(strings.Repeat("─", 40))

	results, err := ipfs.Sync(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}

	if len(results) == 0 {
		fmt.Println("No snapshots found in manifest.")
		return
	}

	var downloaded, skipped, failed int
	for _, r := range results {
		switch {
		case r.Error != nil:
			failed++
			fmt.Printf("  ✗  %s\n     %v\n", label(r), r.Error)
		case r.Action == "downloaded":
			downloaded++
			fmt.Printf("  ✓  %-45s  %s  %v\n", label(r), formatBytes(r.Size), r.Duration.Round(1e6))
		default:
			skipped++
			fmt.Printf("  -  %s  (already cached)\n", label(r))
		}
	}

	fmt.Printf("\nDone: %d downloaded, %d skipped, %d errors\n", downloaded, skipped, failed)
	if failed > 0 {
		os.Exit(1)
	}
}

// label returns "Name (URL)" when a name is set, otherwise just URL.
func label(r ipfs.SyncResult) string {
	if r.Name != "" {
		return fmt.Sprintf("%s (%s)", r.Name, r.SnapshotURL)
	}
	return r.SnapshotURL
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
