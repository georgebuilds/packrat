package osm

// EstimateSize estimates download size for a bounding box.
// Rough heuristic: ~1 MB per km² for average density.
func EstimateSize(bbox BoundingBox) int64 {
	area := bbox.AreaKm2()
	estimateMB := area * 1.0
	return int64(estimateMB * 1024 * 1024)
}
