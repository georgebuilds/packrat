package rss

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mmcdole/gofeed"
	"github.com/georgebuilds/packrat/internal/config"

	_ "modernc.org/sqlite"
)

// SyncResult records what happened for one feed during a sync run.
type SyncResult struct {
	FeedURL  string
	Name     string
	NewItems int
	Action   string // "synced", "unchanged", "skipped"
	Error    error
	Duration time.Duration
}

// Sync loads the manifest at manifestPath and archives new items from all
// enabled feeds.
func Sync(manifestPath string) ([]SyncResult, error) {
	manifest, err := config.LoadManifest(manifestPath)
	if err != nil {
		return nil, err
	}

	var results []SyncResult
	fp := gofeed.NewParser()

	for _, feed := range manifest.Feeds {
		start := time.Now()

		if !feed.Enabled {
			results = append(results, SyncResult{
				FeedURL:  feed.URL,
				Name:     feed.Name,
				Action:   "skipped",
				Duration: time.Since(start),
			})
			continue
		}

		slug := slugify(feed.Name)
		feedDir := filepath.Join(manifest.Settings.StorageBase, "feeds", slug)
		itemsDir := filepath.Join(feedDir, "items")
		if err := os.MkdirAll(itemsDir, 0o755); err != nil {
			results = append(results, SyncResult{
				FeedURL:  feed.URL,
				Name:     feed.Name,
				Action:   "skipped",
				Error:    err,
				Duration: time.Since(start),
			})
			continue
		}

		dbPath := filepath.Join(feedDir, "feed.db")
		db, err := initFeedDB(dbPath)
		if err != nil {
			results = append(results, SyncResult{
				FeedURL:  feed.URL,
				Name:     feed.Name,
				Action:   "skipped",
				Error:    err,
				Duration: time.Since(start),
			})
			continue
		}
		defer db.Close()

		parsedFeed, err := fp.ParseURL(feed.URL)
		if err != nil {
			results = append(results, SyncResult{
				FeedURL:  feed.URL,
				Name:     feed.Name,
				Action:   "skipped",
				Error:    err,
				Duration: time.Since(start),
			})
			continue
		}

		newItems := 0
		for _, item := range parsedFeed.Items {
			var exists bool
			db.QueryRow("SELECT 1 FROM items WHERE guid = ?", item.GUID).Scan(&exists)
			if exists {
				continue
			}

			contentHash := hashString(item.Content)
			timestamp := time.Now().Unix()
			contentFile := fmt.Sprintf("%d-%s.html", timestamp, slugify(item.Title))

			contentPath := filepath.Join(itemsDir, contentFile)
			os.WriteFile(contentPath, []byte(item.Content), 0o644)

			var publishedAt int64
			if item.PublishedParsed != nil {
				publishedAt = item.PublishedParsed.Unix()
			}

			_, err = db.Exec(`
				INSERT INTO items (guid, title, url, published_at, content_hash, content_file, fetched_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)
			`, item.GUID, item.Title, item.Link,
				publishedAt, contentHash, contentFile, timestamp)

			if err == nil {
				newItems++
			}
		}

		action := "unchanged"
		if newItems > 0 {
			action = "synced"
		}

		results = append(results, SyncResult{
			FeedURL:  feed.URL,
			Name:     feed.Name,
			NewItems: newItems,
			Action:   action,
			Duration: time.Since(start),
		})
	}

	return results, nil
}

func initFeedDB(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS items (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			guid         TEXT    UNIQUE NOT NULL,
			title        TEXT    NOT NULL,
			url          TEXT,
			published_at INTEGER,
			content_hash TEXT    NOT NULL,
			content_file TEXT    NOT NULL,
			fetched_at   INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_guid      ON items(guid);
		CREATE INDEX IF NOT EXISTS idx_published ON items(published_at);
	`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func hashString(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h)
}

func slugify(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "-")
	if len(s) > 50 {
		s = s[:50]
	}
	return s
}
