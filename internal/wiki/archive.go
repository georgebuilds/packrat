package wiki

import (
	"os"
	"path/filepath"
	"time"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/storage"
	"github.com/georgebuilds/packrat/internal/web"
)

// SyncResult records what happened for one Wikipedia page during a sync run.
type SyncResult struct {
	PageURL  string
	Name     string
	Action   string // "archived", "unchanged", "skipped"
	Error    error
	Duration time.Duration
	Size     int64
}

// Sync loads the manifest at manifestPath and archives all enabled Wikipedia
// pages that have changed since the last fetch.
func Sync(manifestPath string) ([]SyncResult, error) {
	manifest, err := config.LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}

	var results []SyncResult
	for _, page := range manifest.WikiPages {
		results = append(results, syncPage(page, manifest.Settings.StorageBase))
	}
	return results, nil
}

func syncPage(page config.WikiPage, storageBase string) SyncResult {
	start := time.Now()

	if !page.Enabled {
		return SyncResult{
			PageURL:  page.URL,
			Name:     page.Name,
			Action:   "skipped",
			Duration: time.Since(start),
		}
	}

	slug := storage.Slugify(page.Name)
	pageDir := filepath.Join(storageBase, "wikipedia", slug)
	contentDir := filepath.Join(pageDir, "content")
	if err := os.MkdirAll(contentDir, 0o755); err != nil {
		return SyncResult{
			PageURL:  page.URL,
			Name:     page.Name,
			Action:   "skipped",
			Error:    err,
			Duration: time.Since(start),
		}
	}

	dbPath := filepath.Join(pageDir, "archive.db")
	db, err := web.InitDB(dbPath)
	if err != nil {
		return SyncResult{
			PageURL:  page.URL,
			Name:     page.Name,
			Action:   "skipped",
			Error:    err,
			Duration: time.Since(start),
		}
	}
	defer db.Close()

	changed, err := web.HasChanged(page.URL, db)
	if err != nil {
		return SyncResult{
			PageURL:  page.URL,
			Name:     page.Name,
			Action:   "skipped",
			Error:    err,
			Duration: time.Since(start),
		}
	}

	if !changed {
		return SyncResult{
			PageURL:  page.URL,
			Name:     page.Name,
			Action:   "unchanged",
			Duration: time.Since(start),
		}
	}

	meta, err := web.Fetch(page.URL, contentDir, db)
	if err != nil {
		return SyncResult{
			PageURL:  page.URL,
			Name:     page.Name,
			Action:   "skipped",
			Error:    err,
			Duration: time.Since(start),
		}
	}

	return SyncResult{
		PageURL:  page.URL,
		Name:     page.Name,
		Action:   "archived",
		Size:     meta.Size,
		Duration: time.Since(start),
	}
}
