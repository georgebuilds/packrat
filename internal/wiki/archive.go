package wiki

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/georgebuilds/packrat/internal/config"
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
		start := time.Now()

		if !page.Enabled {
			results = append(results, SyncResult{
				PageURL:  page.URL,
				Name:     page.Name,
				Action:   "skipped",
				Duration: time.Since(start),
			})
			continue
		}

		slug := slugify(page.Name)
		pageDir := filepath.Join(manifest.Settings.StorageBase, "wikipedia", slug)
		contentDir := filepath.Join(pageDir, "content")
		if err := os.MkdirAll(contentDir, 0o755); err != nil {
			results = append(results, SyncResult{
				PageURL:  page.URL,
				Name:     page.Name,
				Action:   "skipped",
				Error:    err,
				Duration: time.Since(start),
			})
			continue
		}

		dbPath := filepath.Join(pageDir, "archive.db")
		db, err := web.InitDB(dbPath)
		if err != nil {
			results = append(results, SyncResult{
				PageURL:  page.URL,
				Name:     page.Name,
				Action:   "skipped",
				Error:    err,
				Duration: time.Since(start),
			})
			continue
		}
		defer db.Close()

		changed, err := web.HasChanged(page.URL, db)
		if err != nil {
			results = append(results, SyncResult{
				PageURL:  page.URL,
				Name:     page.Name,
				Action:   "skipped",
				Error:    err,
				Duration: time.Since(start),
			})
			continue
		}

		if !changed {
			results = append(results, SyncResult{
				PageURL:  page.URL,
				Name:     page.Name,
				Action:   "unchanged",
				Duration: time.Since(start),
			})
			continue
		}

		meta, err := web.Fetch(page.URL, contentDir, db)
		if err != nil {
			results = append(results, SyncResult{
				PageURL:  page.URL,
				Name:     page.Name,
				Action:   "skipped",
				Error:    err,
				Duration: time.Since(start),
			})
			continue
		}

		results = append(results, SyncResult{
			PageURL:  page.URL,
			Name:     page.Name,
			Action:   "archived",
			Size:     meta.Size,
			Duration: time.Since(start),
		})
	}

	return results, nil
}

func slugify(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "-")
	return s
}
