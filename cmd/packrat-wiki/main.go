package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/georgebuilds/packrat/internal/wiki"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
	manifestPath := filepath.Join(home, ".packrat", "packrat.toml")

	fmt.Println("packrat-wiki — Wikipedia page archival")
	fmt.Println(strings.Repeat("─", 40))

	results, err := wiki.Sync(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}

	if len(results) == 0 {
		fmt.Println("No wiki pages found in manifest.")
		return
	}

	var archived, unchanged, skipped, failed int
	for _, r := range results {
		switch {
		case r.Error != nil:
			failed++
			fmt.Printf("  ✗  %s\n     %v\n", label(r), r.Error)
		case r.Action == "archived":
			archived++
			fmt.Printf("  ✓  %-55s  %s  %v\n", label(r), formatBytes(r.Size), r.Duration.Round(1e6))
		case r.Action == "unchanged":
			unchanged++
			fmt.Printf("  -  %s  (unchanged)\n", label(r))
		default:
			skipped++
			fmt.Printf("  -  %s  (skipped)\n", label(r))
		}
	}

	fmt.Printf("\nDone: %d archived, %d unchanged, %d skipped, %d errors\n",
		archived, unchanged, skipped, failed)
	if failed > 0 {
		os.Exit(1)
	}
}

func label(r wiki.SyncResult) string {
	if r.Name != "" {
		return fmt.Sprintf("%s (%s)", r.Name, r.PageURL)
	}
	return r.PageURL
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
