package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/osm"
)

func TestDrawnMapSelectionPromptsForDownloadableRegion(t *testing.T) {
	m := NewOSMMapModel(36, -95, 12)
	m.mode = modeDraw
	m.Selection = &osm.BoundingBox{MinLat: 35, MaxLat: 37, MinLng: -96, MaxLng: -94}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := next.(OSMMapModel)
	if updated.Done || !strings.Contains(updated.View(), "Geofabrik") {
		t.Fatalf("expected Geofabrik guidance before saving, done=%v view=%q", updated.Done, updated.View())
	}
}

func TestMapSavesConfirmedGeofabrikRegion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "packrat.toml")
	if err := config.WriteManifest(path, &config.Manifest{}); err != nil {
		t.Fatal(err)
	}
	m := model{state: stateOSMMap, manifestPath: path}
	m.osmMap = NewOSMMapModel(36, -95, 12).openRegionLookup()
	m.osmMap.regionRequest = 1
	next, _ := m.updateOSMMap(regionLookupMsg{request: 1, region: &osm.Region{
		Name: "Oklahoma", Source: "geofabrik", URL: "https://download.geofabrik.de/north-america/us/oklahoma-latest.osm.pbf",
	}})
	m = next.(model)
	before, err := config.LoadManifest(path)
	if err != nil || len(before.OSMRegions) != 0 {
		t.Fatalf("catalogue lookup persisted before confirmation: %v", err)
	}
	if !strings.Contains(m.osmMap.View(), "Oklahoma") {
		t.Fatal("confirmation omits region name")
	}
	_, _ = m.updateOSMMap(tea.KeyMsg{Type: tea.KeyEnter})
	after, err := config.LoadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.OSMRegions) != 1 || !after.OSMRegions[0].Enabled || after.OSMRegions[0].Source != "geofabrik" || after.OSMRegions[0].URL == "" {
		t.Fatalf("invalid saved region: %+v", after.OSMRegions)
	}
}

func TestReopenedMapLookupIgnoresCancelledResult(t *testing.T) {
	m := NewOSMMapModel(36, -95, 12).openRegionLookup()
	m.searchInput.SetValue("Oklahoma")
	pending, cmd := m.updateRegionLookup(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected a pending lookup")
	}
	inflight := pending.(OSMMapModel)
	cancelled, _ := inflight.Update(tea.KeyMsg{Type: tea.KeyEsc})
	reopened := cancelled.(OSMMapModel).openRegionLookup()
	next, _ := reopened.Update(regionLookupMsg{request: inflight.regionRequest, region: &osm.Region{Name: "Oklahoma"}})
	if got := next.(OSMMapModel); got.mode != modeRegionLookup || got.Region != nil {
		t.Fatal("cancelled lookup replaced the reopened picker")
	}
}
