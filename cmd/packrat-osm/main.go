package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/georgebuilds/packrat/internal/osm"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
	manifestPath := filepath.Join(home, ".packrat", "packrat.toml")

	fmt.Println("packrat-osm — OpenStreetMap region download")
	fmt.Println(strings.Repeat("─", 40))

	results, err := osm.Sync(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}

	if len(results) == 0 {
		fmt.Println("No OSM regions found in manifest.")
		return
	}

	var downloaded, upToDate, failed int
	for _, r := range results {
		switch {
		case r.Error != nil:
			failed++
			fmt.Printf("  ✗  %s\n     %v\n", r.Region.Name, r.Error)
		case r.Action == "downloaded":
			downloaded++
			fmt.Printf("  ✓  %-45s  %s  %v\n",
				r.Region.Name, formatBytes(r.BytesWritten), r.Duration.Round(1e6))
		default:
			upToDate++
			fmt.Printf("  -  %s  (up-to-date)\n", r.Region.Name)
		}
	}

	fmt.Printf("\nDone: %d downloaded, %d up-to-date, %d errors\n",
		downloaded, upToDate, failed)
	if failed > 0 {
		os.Exit(1)
	}
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}
