package hf

import (
	"path/filepath"
	"testing"

	"github.com/georgebuilds/packrat/internal/config"
)

// TestHFModelURLAndDisplay locks the canonical clone-URL shape that storage
// .MirrorPath relies on and the menu/log display string.
func TestHFModelURLAndDisplay(t *testing.T) {
	m := config.HFModel{Owner: "openai-community", Name: "gpt2"}
	if got, want := m.URL(), "https://huggingface.co/openai-community/gpt2"; got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
	if got, want := m.DisplayName(), "openai-community/gpt2"; got != want {
		t.Errorf("DisplayName = %q, want %q", got, want)
	}
}

// TestSyncEmptyManifest checks the no-models short-circuit so callers don't
// need to special-case zero-length results.
func TestSyncEmptyManifest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packrat.toml")
	mf := &config.Manifest{Settings: config.Settings{StorageBase: filepath.Join(dir, "data")}}
	if err := config.WriteManifest(path, mf); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}

	results, err := Sync(path)
	if err != nil {
		t.Fatalf("Sync(empty): %v", err)
	}
	if len(results) != 0 {
		t.Errorf("Sync(empty) results = %d, want 0", len(results))
	}
}

// TestSyncMissingStorageBase checks the precondition error matches the
// surrounding source packages so the TUI surfaces a consistent message.
func TestSyncMissingStorageBase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packrat.toml")
	mf := &config.Manifest{
		HFModels: []config.HFModel{{Owner: "x", Name: "y", Enabled: true}},
	}
	if err := config.WriteManifest(path, mf); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}
	if _, err := Sync(path); err == nil {
		t.Errorf("Sync without storage_base = nil, want error")
	}
}

// TestSyncResultMappingForDisabled verifies that disabled HFModels surface
// as a "skipped" SyncResult with the original HFModel populated — i.e. the
// URL→model map round-trips through git.SyncRepos correctly without ever
// touching the network or git binary.
func TestSyncResultMappingForDisabled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "packrat.toml")
	mf := &config.Manifest{
		Settings: config.Settings{StorageBase: filepath.Join(dir, "data")},
		HFModels: []config.HFModel{
			{Owner: "openai-community", Name: "gpt2", Enabled: false},
			{Owner: "meta-llama", Name: "Llama-3.2-1B", Enabled: false},
		},
	}
	if err := config.WriteManifest(path, mf); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}

	results, err := Sync(path)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	for i, r := range results {
		if r.Action != "skipped" {
			t.Errorf("results[%d].Action = %q, want %q", i, r.Action, "skipped")
		}
		if r.Model.Owner == "" || r.Model.Name == "" {
			t.Errorf("results[%d].Model not populated: %+v", i, r.Model)
		}
	}
}
