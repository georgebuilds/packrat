package osm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

const geofabrikIndexURL = "https://download.geofabrik.de/index-v1.json"

// geofabrikIndex is the root GeoJSON FeatureCollection returned by Geofabrik.
type geofabrikIndex struct {
	Features []geofabrikFeature `json:"features"`
}

// geofabrikFeature is one entry in the Geofabrik region catalogue.
// Geometry is at the feature level (standard GeoJSON); bbox extraction
// is deferred to Part 2.
type geofabrikFeature struct {
	Properties geofabrikProperties `json:"properties"`
	// Geometry is captured as raw JSON so Part 2 can parse it without
	// changing the struct layout.
	Geometry json.RawMessage `json:"geometry"`
}

type geofabrikProperties struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URLs struct {
		PBF string `json:"pbf"`
	} `json:"urls"`
}

// FetchGeofabrikIndex downloads the Geofabrik region catalogue.
func FetchGeofabrikIndex() (*geofabrikIndex, error) {
	resp, err := http.Get(geofabrikIndexURL)
	if err != nil {
		return nil, fmt.Errorf("fetching geofabrik index: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("geofabrik index returned HTTP %d", resp.StatusCode)
	}

	var index geofabrikIndex
	if err := json.NewDecoder(resp.Body).Decode(&index); err != nil {
		return nil, fmt.Errorf("decoding geofabrik index: %w", err)
	}
	return &index, nil
}

// FindRegion searches the Geofabrik catalogue for a region whose name
// contains the given search string (case-insensitive). Returns the first match.
// Bbox fields are left at zero for now; Part 2 will add geometry parsing.
func FindRegion(name string) (*Region, error) {
	index, err := FetchGeofabrikIndex()
	if err != nil {
		return nil, err
	}

	lower := strings.ToLower(name)
	for _, f := range index.Features {
		if strings.Contains(strings.ToLower(f.Properties.Name), lower) {
			if f.Properties.URLs.PBF == "" {
				continue // no PBF available for this entry
			}
			return &Region{
				Name:   f.Properties.Name,
				Source: "geofabrik",
				URL:    f.Properties.URLs.PBF,
				// MinLat/MaxLat/MinLng/MaxLng populated by Part 2
			}, nil
		}
	}

	return nil, fmt.Errorf("region not found in Geofabrik catalogue: %q", name)
}

// ListAvailableRegions returns the display names of all Geofabrik regions
// that have a PBF download URL.
func ListAvailableRegions() ([]string, error) {
	index, err := FetchGeofabrikIndex()
	if err != nil {
		return nil, err
	}

	var names []string
	for _, f := range index.Features {
		if f.Properties.URLs.PBF != "" {
			names = append(names, f.Properties.Name)
		}
	}
	return names, nil
}
