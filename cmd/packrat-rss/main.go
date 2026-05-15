package main

import (
	"fmt"
	"os"

	"github.com/georgebuilds/packrat/internal/cli"
	"github.com/georgebuilds/packrat/internal/rss"
)

func main() {
	manifestPath, err := cli.ManifestPath()
	cli.FailOnError(err, "fatal")

	cli.PrintHeader(os.Stdout, "packrat-rss — RSS/Atom feed archival")

	results, err := rss.Sync(manifestPath)
	cli.FailOnError(err, "fatal")

	if len(results) == 0 {
		fmt.Println("No feeds found in manifest.")
		return
	}

	var c cli.Counter
	for _, r := range results {
		lbl := cli.Label(r.Name, r.FeedURL)
		switch {
		case r.Error != nil:
			c.Inc("failed")
			fmt.Printf("  ✗  %s\n     %v\n", lbl, r.Error)
		case r.Action == "synced":
			c.Inc("synced")
			fmt.Printf("  ✓  %-55s  +%d items  %v\n", lbl, r.NewItems, r.Duration.Round(1e6))
		case r.Action == "unchanged":
			c.Inc("unchanged")
			fmt.Printf("  -  %s  (no new items)\n", lbl)
		default:
			c.Inc("skipped")
			fmt.Printf("  -  %s  (skipped)\n", lbl)
		}
	}

	fmt.Printf("\nDone: %d synced, %d unchanged, %d skipped, %d errors\n",
		c.Get("synced"), c.Get("unchanged"), c.Get("skipped"), c.Get("failed"))
	if c.Get("failed") > 0 {
		os.Exit(1)
	}
}
