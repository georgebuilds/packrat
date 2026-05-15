package main

import (
	"fmt"
	"os"

	"github.com/georgebuilds/packrat/internal/cli"
	"github.com/georgebuilds/packrat/internal/osm"
)

func main() {
	manifestPath, err := cli.ManifestPath()
	cli.FailOnError(err, "fatal")

	cli.PrintHeader(os.Stdout, "packrat-osm — OpenStreetMap region download")

	results, err := osm.Sync(manifestPath)
	cli.FailOnError(err, "fatal")

	if len(results) == 0 {
		fmt.Println("No OSM regions found in manifest.")
		return
	}

	var c cli.Counter
	for _, r := range results {
		switch {
		case r.Error != nil:
			c.Inc("failed")
			fmt.Printf("  ✗  %s\n     %v\n", r.Region.Name, r.Error)
		case r.Action == "downloaded":
			c.Inc("downloaded")
			fmt.Printf("  ✓  %-45s  %s  %v\n",
				r.Region.Name, cli.FormatBytes(r.BytesWritten), r.Duration.Round(1e6))
		default:
			c.Inc("up-to-date")
			fmt.Printf("  -  %s  (up-to-date)\n", r.Region.Name)
		}
	}

	fmt.Printf("\nDone: %d downloaded, %d up-to-date, %d errors\n",
		c.Get("downloaded"), c.Get("up-to-date"), c.Get("failed"))
	if c.Get("failed") > 0 {
		os.Exit(1)
	}
}
