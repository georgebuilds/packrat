package osm

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/storage"
)

// Sync loads the manifest at manifestPath and downloads all enabled OSM regions.
func Sync(manifestPath string) ([]DownloadResult, error) {
	manifest, err := config.LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(manifest.Settings.StorageBase) == "" {
		return nil, fmt.Errorf("manifest %s: settings.storage_base is not set", manifestPath)
	}

	var results []DownloadResult
	for _, osmRegion := range manifest.OSMRegions {
		if !osmRegion.Enabled {
			continue
		}
		results = append(results, syncRegion(manifest.Settings.StorageBase, osmRegion))
	}
	return results, nil
}

func syncRegion(storageBase string, osmRegion config.OSMRegion) DownloadResult {
	region := Region{
		Name:   osmRegion.Name,
		MinLat: osmRegion.MinLat,
		MinLng: osmRegion.MinLng,
		MaxLat: osmRegion.MaxLat,
		MaxLng: osmRegion.MaxLng,
		Source: osmRegion.Source,
		URL:    osmRegion.URL,
	}

	regionDir := filepath.Join(storageBase, "osm", storage.Slugify(osmRegion.Name))
	if err := os.MkdirAll(regionDir, 0o755); err != nil {
		return DownloadResult{Region: region, Action: "skipped", Error: err}
	}

	db, err := InitDB(filepath.Join(regionDir, "region.db"))
	if err != nil {
		return DownloadResult{Region: region, Action: "skipped", Error: err}
	}
	defer db.Close()

	if region.Source == "geofabrik" && region.URL == "" {
		resolved, err := FindRegion(region.Name)
		if err != nil {
			return DownloadResult{Region: region, Action: "skipped", Error: err}
		}
		region.URL = resolved.URL
	}

	// TODO(osm): support custom bbox regions via Geofabrik bbox-containment
	// lookup or Overpass API export. Until then, the OSM map selector
	// produces Source="custom" rows with no URL, which would crash the
	// downloader with an empty-scheme error — surface a clean skip instead.
	if region.URL == "" {
		return DownloadResult{
			Region: region,
			Action: "skipped",
			Error:  fmt.Errorf("custom bbox region %q has no download URL — pick a Geofabrik region (Overpass support not yet implemented)", region.Name),
		}
	}

	result, err := Download(region, regionDir, db)
	if err != nil {
		return DownloadResult{Region: region, Action: "skipped", Error: err}
	}
	return *result
}
