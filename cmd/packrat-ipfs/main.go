package main

import (
	"fmt"
	"os"

	"github.com/georgebuilds/packrat/internal/cli"
	"github.com/georgebuilds/packrat/internal/ipfs"
)

func main() {
	manifestPath, err := cli.ManifestPath()
	cli.FailOnError(err, "fatal")

	cli.PrintHeader(os.Stdout, "packrat-ipfs — IPFS snapshot sync")

	results, err := ipfs.Sync(manifestPath)
	cli.FailOnError(err, "fatal")

	if len(results) == 0 {
		fmt.Println("No snapshots found in manifest.")
		return
	}

	var c cli.Counter
	for _, r := range results {
		lbl := cli.Label(r.Name, r.SnapshotURL)
		switch {
		case r.Error != nil:
			c.Inc("failed")
			fmt.Printf("  ✗  %s\n     %v\n", lbl, r.Error)
		case r.Action == "downloaded":
			c.Inc("downloaded")
			fmt.Printf("  ✓  %-45s  %s  %v\n", lbl, cli.FormatBytes(r.Size), r.Duration.Round(1e6))
		default:
			c.Inc("skipped")
			fmt.Printf("  -  %s  (already cached)\n", lbl)
		}
	}

	fmt.Printf("\nDone: %d downloaded, %d skipped, %d errors\n",
		c.Get("downloaded"), c.Get("skipped"), c.Get("failed"))
	if c.Get("failed") > 0 {
		os.Exit(1)
	}
}
