package rss

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/storage"
	"github.com/mmcdole/gofeed"

	_ "modernc.org/sqlite"
)

// httpClient is a bounded HTTP client used for all outbound calls in this
// package, including gofeed parsing.
var httpClient = &http.Client{
	Transport: &http.Transport{
		DialContext: (&net.Dialer{
			Timeout: 15 * time.Second,
		}).DialContext,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       60 * time.Second,
	},
	Timeout: 2 * time.Minute,
}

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
	if strings.TrimSpace(manifest.Settings.StorageBase) == "" {
		return nil, fmt.Errorf("manifest %s: settings.storage_base is not set", manifestPath)
	}

	fp := gofeed.NewParser()
	fp.Client = httpClient

	var results []SyncResult
	for _, feed := range manifest.Feeds {
		results = append(results, syncFeed(feed, manifest.Settings.StorageBase, fp))
	}
	return results, nil
}

func syncFeed(feed config.Feed, storageBase string, fp *gofeed.Parser) SyncResult {
	start := time.Now()

	if !feed.Enabled {
		return SyncResult{
			FeedURL:  feed.URL,
			Name:     feed.Name,
			Action:   "skipped",
			Duration: time.Since(start),
		}
	}

	slug := storage.Slugify(feed.Name)
	feedDir := filepath.Join(storageBase, "feeds", slug)
	itemsDir := filepath.Join(feedDir, "items")
	if err := os.MkdirAll(itemsDir, 0o755); err != nil {
		return SyncResult{
			FeedURL:  feed.URL,
			Name:     feed.Name,
			Action:   "skipped",
			Error:    err,
			Duration: time.Since(start),
		}
	}

	dbPath := filepath.Join(feedDir, "feed.db")
	db, err := initFeedDB(dbPath)
	if err != nil {
		return SyncResult{
			FeedURL:  feed.URL,
			Name:     feed.Name,
			Action:   "skipped",
			Error:    err,
			Duration: time.Since(start),
		}
	}
	defer db.Close()

	parsedFeed, err := fp.ParseURL(feed.URL)
	if err != nil {
		return SyncResult{
			FeedURL:  feed.URL,
			Name:     feed.Name,
			Action:   "skipped",
			Error:    err,
			Duration: time.Since(start),
		}
	}

	legacyIdentity, err := readLegacyIdentity(db)
	if err != nil {
		return SyncResult{FeedURL: feed.URL, Name: feed.Name, Action: "skipped", Error: err, Duration: time.Since(start)}
	}

	newItems := 0
	for _, item := range parsedFeed.Items {
		var contentHash string
		var publishedAt int64
		if item.PublishedParsed != nil {
			publishedAt = item.PublishedParsed.Unix()
		}
		guid := item.GUID
		if guid == "" {
			contentHash = hashString(item.Content)
			guid = fallbackGUID(item.Link, item.Title, publishedAt, contentHash, item.Description)
			if legacyIdentity != "" && legacyIdentity == fallbackGUID(item.Link, item.Title, publishedAt, contentHash, "") {
				if _, err := db.Exec("UPDATE OR IGNORE items SET guid = ? WHERE guid = ''", guid); err != nil {
					return SyncResult{FeedURL: feed.URL, Name: feed.Name, NewItems: newItems, Action: "skipped",
						Error: fmt.Errorf("updating legacy item without GUID: %w", err), Duration: time.Since(start)}
				}
				legacyIdentity = ""
			}
		}

		var seen int
		err := db.QueryRow("SELECT 1 FROM items WHERE guid = ?", guid).Scan(&seen)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return SyncResult{
				FeedURL:  feed.URL,
				Name:     feed.Name,
				NewItems: newItems,
				Action:   "skipped",
				Error:    fmt.Errorf("lookup guid %q: %w", guid, err),
				Duration: time.Since(start),
			}
		}

		if contentHash == "" {
			contentHash = hashString(item.Content)
		}
		now := time.Now()
		timestamp := now.Unix()
		contentFile := fmt.Sprintf("%d-%s.html", now.UnixNano(), storage.Slugify(item.Title))

		contentPath := filepath.Join(itemsDir, contentFile)
		if err := os.WriteFile(contentPath, []byte(item.Content), 0o644); err != nil {
			return SyncResult{
				FeedURL:  feed.URL,
				Name:     feed.Name,
				NewItems: newItems,
				Action:   "skipped",
				Error:    fmt.Errorf("write item %q: %w", guid, err),
				Duration: time.Since(start),
			}
		}

		_, err = db.Exec(`
			INSERT INTO items (guid, title, url, published_at, content_hash, content_file, fetched_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, guid, item.Title, item.Link,
			publishedAt, contentHash, contentFile, timestamp)
		if err != nil {
			os.Remove(contentPath)
			return SyncResult{
				FeedURL:  feed.URL,
				Name:     feed.Name,
				NewItems: newItems,
				Action:   "skipped",
				Error:    fmt.Errorf("insert item %q: %w", guid, err),
				Duration: time.Since(start),
			}
		}
		newItems++
	}

	action := "unchanged"
	if newItems > 0 {
		action = "synced"
	}

	return SyncResult{
		FeedURL:  feed.URL,
		Name:     feed.Name,
		NewItems: newItems,
		Action:   action,
		Duration: time.Since(start),
	}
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

func fallbackGUID(link, title string, publishedAt int64, contentHash, description string) string {
	if link != "" {
		return "packrat:link:" + hashString(link)
	}
	return "packrat:item:" + hashString(fmt.Sprintf("%q %d %s %q", title, publishedAt, contentHash, description))
}

// The old empty-key row has no stored description. Match it to the first
// current item with the same archived fields before assigning a new identity.
func readLegacyIdentity(db *sql.DB) (string, error) {
	var title, link, contentHash string
	var publishedAt int64
	err := db.QueryRow(`
		SELECT title, COALESCE(url, ''), COALESCE(published_at, 0), content_hash
		FROM items WHERE guid = ''
	`).Scan(&title, &link, &publishedAt, &contentHash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading legacy item without GUID: %w", err)
	}
	return fallbackGUID(link, title, publishedAt, contentHash, ""), nil
}

func hashString(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h)
}
