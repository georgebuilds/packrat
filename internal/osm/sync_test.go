package osm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/georgebuilds/packrat/internal/config"
)

func TestSyncRejectsEmptyStorageBase(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)

	manifestPath := filepath.Join(t.TempDir(), "packrat.toml")
	m := &config.Manifest{
		OSMRegions: []config.OSMRegion{
			{Name: "Custom Area", Source: "custom", Enabled: true},
		},
	}
	if err := config.WriteManifest(manifestPath, m); err != nil {
		t.Fatal(err)
	}

	_, err := Sync(manifestPath)
	if err == nil || !strings.Contains(err.Error(), "storage_base") {
		t.Fatalf("Sync() error = %v, want storage_base validation error", err)
	}
	if _, statErr := os.Stat(filepath.Join(cwd, "osm")); !os.IsNotExist(statErr) {
		t.Fatalf("expected no osm directory in cwd, stat err = %v", statErr)
	}
}
