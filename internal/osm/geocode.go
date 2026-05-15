package osm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// GeoResult is a single place-name search result from Nominatim.
type GeoResult struct {
	Name string
	Lat  float64
	Lng  float64
}

var (
	geocodeMu       sync.Mutex
	geocodeLastCall time.Time
)

// Geocode searches for a place name using the Nominatim API.
// Nominatim requires at most 1 request per second; consecutive calls are
// throttled accordingly.
func Geocode(query string) ([]GeoResult, error) {
	params := url.Values{
		"q":      {query},
		"format": {"json"},
		"limit":  {"5"},
	}

	req, err := http.NewRequest("GET",
		"https://nominatim.openstreetmap.org/search?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Packrat/1.0 (OSM archival tool; github.com/georgebuilds/packrat)")

	geocodeMu.Lock()
	if !geocodeLastCall.IsZero() {
		if wait := time.Second - time.Since(geocodeLastCall); wait > 0 {
			time.Sleep(wait)
		}
	}
	geocodeLastCall = time.Now()
	geocodeMu.Unlock()

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("nominatim returned %d", resp.StatusCode)
	}

	var raw []struct {
		DisplayName string `json:"display_name"`
		Lat         string `json:"lat"`
		Lon         string `json:"lon"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}

	results := make([]GeoResult, 0, len(raw))
	for _, d := range raw {
		lat, err := strconv.ParseFloat(d.Lat, 64)
		if err != nil {
			continue
		}
		lng, err := strconv.ParseFloat(d.Lon, 64)
		if err != nil {
			continue
		}
		results = append(results, GeoResult{
			Name: d.DisplayName,
			Lat:  lat,
			Lng:  lng,
		})
	}

	return results, nil
}
