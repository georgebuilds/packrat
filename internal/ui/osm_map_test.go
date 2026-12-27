package ui

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/osm"
)

func TestDrawnMapSelectionPromptsForDownloadableRegion(t *testing.T) {
	m := NewOSMMapModel(36, -95, 12)
	m.mode = modeDraw
	m.Selection = &osm.BoundingBox{MinLat: 35, MaxLat: 37, MinLng: -96, MaxLng: -94}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	updated := next.(OSMMapModel)
	if updated.Done || !strings.Contains(updated.View().Content, "Geofabrik") {
		t.Fatalf("expected Geofabrik guidance before saving, done=%v view=%q", updated.Done, updated.View().Content)
	}
}

func TestMapSavesConfirmedGeofabrikRegion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "packrat.toml")
	if err := config.WriteManifest(path, &config.Manifest{}); err != nil {
		t.Fatal(err)
	}
	m := model{state: stateOSMMap, manifestPath: path}
	m.osmMap, _ = NewOSMMapModel(36, -95, 12).openRegionLookup()
	m.osmMap.regionRequest = 1
	next, _ := m.updateOSMMap(regionLookupMsg{request: 1, region: &osm.Region{
		Name: "Oklahoma", Source: "geofabrik", URL: "https://download.geofabrik.de/north-america/us/oklahoma-latest.osm.pbf",
	}})
	m = next.(model)
	before, err := config.LoadManifest(path)
	if err != nil || len(before.OSMRegions) != 0 {
		t.Fatalf("catalogue lookup persisted before confirmation: %v", err)
	}
	if !strings.Contains(m.osmMap.View().Content, "Oklahoma") {
		t.Fatal("confirmation omits region name")
	}
	_, _ = m.updateOSMMap(tea.KeyPressMsg{Code: tea.KeyEnter})
	after, err := config.LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.OSMRegions) != 1 || !after.OSMRegions[0].Enabled || after.OSMRegions[0].Source != "geofabrik" || after.OSMRegions[0].URL == "" {
		t.Fatalf("invalid saved region: %+v", after.OSMRegions)
	}
}

func TestReopenedMapLookupIgnoresCancelledResult(t *testing.T) {
	m, _ := NewOSMMapModel(36, -95, 12).openRegionLookup()
	m.searchInput.SetValue("Oklahoma")
	pending, cmd := m.updateRegionLookup(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected a pending lookup")
	}
	inflight := pending.(OSMMapModel)
	cancelled, _ := inflight.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	reopened, _ := cancelled.(OSMMapModel).openRegionLookup()
	next, _ := reopened.Update(regionLookupMsg{request: inflight.regionRequest, region: &osm.Region{Name: "Oklahoma"}})
	if got := next.(OSMMapModel); got.mode != modeRegionLookup || got.Region != nil {
		t.Fatal("cancelled lookup replaced the reopened picker")
	}
}

func writeTestTilePNG(t *testing.T, cacheDir string, style osm.TileStyle, z, x, y int) {
	t.Helper()
	p := filepath.Join(cacheDir, string(style), fmt.Sprintf("%d/%d/%d.png", z, x, y))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 10, G: 120, B: 200, A: 255})
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func runBatchForTileComplete(cmd tea.Cmd) (tilesCompleteMsg, bool) {
	if cmd == nil {
		return tilesCompleteMsg{}, false
	}
	msg := cmd()
	switch v := msg.(type) {
	case tilesCompleteMsg:
		return v, true
	case tea.BatchMsg:
		for _, sub := range v {
			if sub == nil {
				continue
			}
			if done, ok := sub().(tilesCompleteMsg); ok {
				return done, true
			}
		}
	}
	return tilesCompleteMsg{}, false
}

func TestFetchTilesDoesNotShortCircuitOnPartialCache(t *testing.T) {
	cacheDir := t.TempDir()
	m := NewOSMMapModel(36.1540, -95.9928, 4).WithDimensions(40, 20)
	m.tileCache = osm.NewTileCache(cacheDir)

	x, y := osm.LatLngToTile(m.centerLat, m.centerLng, m.zoom)
	writeTestTilePNG(t, cacheDir, m.tileCache.Style(), m.zoom, x, y)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if msg, ok := runBatchForTileComplete(m.fetchTiles(ctx)); ok {
		t.Fatalf("partial tile cache short-circuited with incomplete render (len=%d)", len(msg.content))
	}

	// Once every tile in the visible grid is cached, the fast path should render immediately.
	offset := mapGridSize / 2
	for dy := -offset; dy <= offset; dy++ {
		for dx := -offset; dx <= offset; dx++ {
			writeTestTilePNG(t, cacheDir, m.tileCache.Style(), m.zoom, x+dx, y+dy)
		}
	}
	if msg, ok := runBatchForTileComplete(m.fetchTiles(ctx)); !ok || msg.content == "" {
		t.Fatalf("full tile cache did not render immediately: ok=%v len=%d", ok, len(msg.content))
	}
}
