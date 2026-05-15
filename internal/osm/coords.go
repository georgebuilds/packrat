package osm

import (
	"math"
)

// Web Mercator latitude limits. Beyond these the projection diverges.
const (
	mercatorMaxLat = 85.05112878
	mercatorMinLat = -85.05112878
)

// LatLng represents a geographic coordinate
type LatLng struct {
	Lat float64
	Lng float64
}

// BoundingBox represents a rectangular geographic area
type BoundingBox struct {
	MinLat float64
	MinLng float64
	MaxLat float64
	MaxLng float64
}

// AreaKm2 calculates the approximate area in square kilometers.
// Uses absolute differences so an inverted bbox returns a non-negative area.
func (bb BoundingBox) AreaKm2() float64 {
	latDiff := math.Abs(bb.MaxLat - bb.MinLat)
	lngDiff := math.Abs(bb.MaxLng - bb.MinLng)

	centerLat := (bb.MinLat + bb.MaxLat) / 2.0
	latRad := centerLat * math.Pi / 180.0

	latKm := latDiff * 111.0
	lngKm := lngDiff * 111.0 * math.Cos(latRad)

	return latKm * lngKm
}

// Center returns the center point of the bounding box
func (bb BoundingBox) Center() LatLng {
	return LatLng{
		Lat: (bb.MinLat + bb.MaxLat) / 2.0,
		Lng: (bb.MinLng + bb.MaxLng) / 2.0,
	}
}

// NormalizeLng wraps a longitude into the [-180, 180] range.
func NormalizeLng(lng float64) float64 {
	if math.IsNaN(lng) || math.IsInf(lng, 0) {
		return 0
	}
	for lng > 180 {
		lng -= 360
	}
	for lng < -180 {
		lng += 360
	}
	return lng
}

// ClampLat clamps a latitude to the Web Mercator valid range.
func ClampLat(lat float64) float64 {
	if math.IsNaN(lat) {
		return 0
	}
	if lat > mercatorMaxLat {
		return mercatorMaxLat
	}
	if lat < mercatorMinLat {
		return mercatorMinLat
	}
	return lat
}

// LatLngToTile converts geographic coordinates to tile coordinates.
// Inputs are normalized/clamped to the Web Mercator valid range.
func LatLngToTile(lat, lng float64, zoom int) (x, y int) {
	lat = ClampLat(lat)
	lng = NormalizeLng(lng)

	n := math.Pow(2, float64(zoom))

	x = int((lng + 180.0) / 360.0 * n)

	latRad := lat * math.Pi / 180.0
	y = int((1.0 - math.Log(math.Tan(latRad)+1.0/math.Cos(latRad))/math.Pi) / 2.0 * n)

	return x, y
}

// TileToLatLng converts tile coordinates to geographic coordinates (top-left corner)
func TileToLatLng(x, y, zoom int) (lat, lng float64) {
	n := math.Pow(2, float64(zoom))

	lng = float64(x)/n*360.0 - 180.0

	latRad := math.Atan(math.Sinh(math.Pi * (1 - 2*float64(y)/n)))
	lat = latRad * 180.0 / math.Pi

	return lat, lng
}

// TileBounds returns the bounding box of a tile
func TileBounds(x, y, zoom int) BoundingBox {
	nwLat, nwLng := TileToLatLng(x, y, zoom)
	seLat, seLng := TileToLatLng(x+1, y+1, zoom)

	return BoundingBox{
		MinLat: seLat,
		MinLng: nwLng,
		MaxLat: nwLat,
		MaxLng: seLng,
	}
}
