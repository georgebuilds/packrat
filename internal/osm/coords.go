package osm

import (
	"math"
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

// AreaKm2 calculates the approximate area in square kilometers
func (bb BoundingBox) AreaKm2() float64 {
	latDiff := bb.MaxLat - bb.MinLat
	lngDiff := bb.MaxLng - bb.MinLng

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

// LatLngToTile converts geographic coordinates to tile coordinates
func LatLngToTile(lat, lng float64, zoom int) (x, y int) {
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
