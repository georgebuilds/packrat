package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/georgebuilds/packrat/internal/osm"
)

func main() {
	lat := 36.1540
	lng := -95.9928
	zoom := 12

	home, _ := os.UserHomeDir()
	cacheDir := filepath.Join(home, ".packrat", "tile-cache")

	cache := osm.NewTileCache(cacheDir)

	x, y := osm.LatLngToTile(lat, lng, zoom)

	fmt.Printf("Fetching tiles for Tulsa (lat=%f, lng=%f, zoom=%d)\n", lat, lng, zoom)
	fmt.Printf("Center tile: %d/%d/%d\n", zoom, x, y)

	grid, err := cache.GetGrid(zoom, x, y, 5)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	termWidth := 80
	termHeight := 20

	rendered := osm.RenderGrid(grid, termWidth, termHeight, osm.ColorDark)
	fmt.Print(rendered)

	fmt.Printf("\nCenter: %.4f°N, %.4f°W | Zoom: %d\n", lat, -lng, zoom)
}
