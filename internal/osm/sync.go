package osm

import (
	"os"
	"path/filepath"

	"github.com/georgebuilds/packrat/internal/config"
)

// Sync loads the manifest at manifestPath and downloads all enabled OSM regions.
func Sync(manifestPath string) ([]DownloadResult, error) {
	manifest, err := config.LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}

	var results []DownloadResult

	for _, osmRegion := range manifest.OSMRegions {
		if !osmRegion.Enabled {
			continue
		}

		regionDir := filepath.Join(manifest.Settings.StorageBase, "osm", slugify(osmRegion.Name))
		if err := os.MkdirAll(regionDir, 0o755); err != nil {
			results = append(results, DownloadResult{
				Region: Region{Name: osmRegion.Name},
				Action: "skipped",
				Error:  err,
			})
			continue
		}

		db, err := InitDB(filepath.Join(regionDir, "region.db"))
		if err != nil {
			results = append(results, DownloadResult{
				Region: Region{Name: osmRegion.Name},
				Action: "skipped",
				Error:  err,
			})
			continue
		}
		defer db.Close()

		region := Region{
			Name:   osmRegion.Name,
			MinLat: osmRegion.MinLat,
			MinLng: osmRegion.MinLng,
			MaxLat: osmRegion.MaxLat,
			MaxLng: osmRegion.MaxLng,
			Source: osmRegion.Source,
			URL:    osmRegion.URL,
		}

		if region.Source == "geofabrik" && region.URL == "" {
			resolved, err := FindRegion(region.Name)
			if err != nil {
				results = append(results, DownloadResult{
					Region: region,
					Action: "skipped",
					Error:  err,
				})
				continue
			}
			region.URL = resolved.URL
		}

		result, err := Download(region, regionDir, db)
		if err != nil {
			results = append(results, DownloadResult{
				Region: region,
				Action: "skipped",
				Error:  err,
			})
			continue
		}

		results = append(results, *result)
	}

	return results, nil
}
