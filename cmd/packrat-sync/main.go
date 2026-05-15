package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/georgebuilds/packrat/internal/git"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
	manifestPath := filepath.Join(home, ".packrat", "packrat.toml")

	fmt.Println("packrat-sync — Git mirror sync")
	fmt.Println(strings.Repeat("─", 40))

	summary, err := git.Sync(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}

	if summary.TotalProcessed() == 0 {
		fmt.Println("No repos found in manifest.")
		return
	}

	cloned := summary.Cloned()
	fetched := summary.Fetched()
	skipped := summary.Skipped()
	failed := summary.Failed()

	if len(cloned) > 0 {
		fmt.Printf("\nCloned (%d):\n", len(cloned))
		for _, r := range cloned {
			fmt.Printf("  ✓  %-55s  %v\n", r.RepoURL, r.Duration.Round(1e6))
		}
	}

	if len(fetched) > 0 {
		fmt.Printf("\nFetched (%d):\n", len(fetched))
		for _, r := range fetched {
			fmt.Printf("  ✓  %-55s  %v\n", r.RepoURL, r.Duration.Round(1e6))
		}
	}

	if len(skipped) > 0 {
		fmt.Printf("\nSkipped (%d, disabled in manifest):\n", len(skipped))
		for _, r := range skipped {
			fmt.Printf("  -  %s\n", r.RepoURL)
		}
	}

	if len(failed) > 0 {
		fmt.Printf("\nErrors (%d):\n", len(failed))
		for _, r := range failed {
			fmt.Printf("  ✗  %s\n     %v\n", r.RepoURL, r.Error)
		}
	}

	fmt.Printf("\nDone: %d cloned, %d fetched, %d skipped, %d errors\n",
		len(cloned), len(fetched), len(skipped), len(failed))

	if summary.HasErrors() {
		os.Exit(1)
	}
}
