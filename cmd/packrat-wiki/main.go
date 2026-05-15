package main

import (
	"fmt"
	"os"

	"github.com/georgebuilds/packrat/internal/cli"
	"github.com/georgebuilds/packrat/internal/wiki"
)

func main() {
	manifestPath, err := cli.ManifestPath()
	cli.FailOnError(err, "fatal")

	cli.PrintHeader(os.Stdout, "packrat-wiki — Wikipedia page archival")

	results, err := wiki.Sync(manifestPath)
	cli.FailOnError(err, "fatal")

	if len(results) == 0 {
		fmt.Println("No wiki pages found in manifest.")
		return
	}

	var c cli.Counter
	for _, r := range results {
		lbl := cli.Label(r.Name, r.PageURL)
		switch {
		case r.Error != nil:
			c.Inc("failed")
			fmt.Printf("  ✗  %s\n     %v\n", lbl, r.Error)
		case r.Action == "archived":
			c.Inc("archived")
			fmt.Printf("  ✓  %-55s  %s  %v\n", lbl, cli.FormatBytes(r.Size), r.Duration.Round(1e6))
		case r.Action == "unchanged":
			c.Inc("unchanged")
			fmt.Printf("  -  %s  (unchanged)\n", lbl)
		default:
			c.Inc("skipped")
			fmt.Printf("  -  %s  (skipped)\n", lbl)
		}
	}

	fmt.Printf("\nDone: %d archived, %d unchanged, %d skipped, %d errors\n",
		c.Get("archived"), c.Get("unchanged"), c.Get("skipped"), c.Get("failed"))
	if c.Get("failed") > 0 {
		os.Exit(1)
	}
}
