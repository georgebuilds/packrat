package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/georgebuilds/packrat/internal/config"
)

func TestManifestFormsRespectExistingWriter(t *testing.T) {
	for _, source := range []string{"map", "wiki"} {
		t.Run(source, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "packrat.toml")
			if err := config.WriteManifest(path, &config.Manifest{}); err != nil {
				t.Fatal(err)
			}
			lock := path + ".lock"
			if err := os.WriteFile(lock, nil, 0600); err != nil {
				t.Fatal(err)
			}
			defer os.Remove(lock)
			done := make(chan error, 1)
			switch source {
			case "map":
				go func() { done <- config.AddOSMRegion(path, config.OSMRegion{Name: "Test"}) }()
			case "wiki":
				m := wikiListModel{manifestPath: path, articleTitle: "Test", articleURL: "https://en.wikipedia.org/wiki/Test"}
				go func() { done <- m.saveToManifestWithDepth(1)().(wikiPageSavedMsg).err }()
			}
			select {
			case err := <-done:
				t.Fatalf("form completed while lock was held: %v", err)
			case <-time.After(150 * time.Millisecond):
			}
			if err := config.WriteManifest(path, &config.Manifest{Repos: []config.Repo{{URL: "https://example.org/a/b"}}}); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(lock); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			m, err := config.LoadManifest(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(m.Repos) != 1 || len(m.OSMRegions)+len(m.WikiPages) != 1 {
				t.Fatalf("lost manifest mutation: %+v", m)
			}
		})
	}
}
