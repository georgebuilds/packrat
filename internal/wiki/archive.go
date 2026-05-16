package wiki

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/storage"
	"github.com/georgebuilds/packrat/internal/web"
)

// Crawl caps. Defense-in-depth alongside config.MaxWikiDepth: even if a
// caller hands us a too-deep WikiPage, BFS short-circuits at MaxWikiDepth
// hops and stops walking after maxTotalFetches pages per root.
const (
	maxLinksPerParent = 50
	maxTotalFetches   = 200
	crawlPolitenessGap = 300 * time.Millisecond
)

// SyncResult records what happened for one Wikipedia page during a sync run.
//
// Consumers (e.g. internal/ui/sync.go's wikiRows projection) read PageURL,
// Name, Action, Error, Duration, and Size as before; the new RelatedFetches,
// RelatedSkipped, and RootFetches fields describe a depth>0 crawl summary
// for the root page only and may catch up in the UI surface later.
type SyncResult struct {
	PageURL  string
	Name     string
	Action   string // "archived", "unchanged", "skipped"
	Error    error
	Duration time.Duration
	Size     int64

	// Depth-crawl counters. RootFetches is 1 when the root page was archived,
	// 0 otherwise (skipped/unchanged). RelatedFetches counts depth>0 pages
	// that were fetched. RelatedSkipped counts links that were dropped due to
	// caps or in-flight dedup. All three are zero for depth=0 pages.
	RootFetches    int
	RelatedFetches int
	RelatedSkipped int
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

// syncPage archives page and, when page.Depth > 0, BFS-walks the related
// Wikipedia article links up to page.Depth hops deep. Related pages reuse
// the same web.Fetch flow under per-slug subdirectories so each ends up with
// its own archive.db + content/ tree.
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

	rootDir, rootDB, err := openPageStore(page.Name, storageBase)
	if err != nil {
		return SyncResult{
			PageURL:  page.URL,
			Name:     page.Name,
			Action:   "skipped",
			Error:    err,
			Duration: time.Since(start),
		}
	}
	defer rootDB.Close()

	rootMeta, rootAction, err := fetchIfChanged(page.URL, rootDir, rootDB)
	if err != nil {
		return SyncResult{
			PageURL:  page.URL,
			Name:     page.Name,
			Action:   "skipped",
			Error:    err,
			Duration: time.Since(start),
		}
	}

	result := SyncResult{
		PageURL:  page.URL,
		Name:     page.Name,
		Action:   rootAction,
		Duration: time.Since(start),
	}
	if rootMeta != nil {
		result.Size = rootMeta.Size
		result.RootFetches = 1
	}

	depth := page.Depth
	if depth < 0 {
		depth = 0
	}
	if depth > config.MaxWikiDepth {
		depth = config.MaxWikiDepth
	}
	if depth == 0 {
		result.Duration = time.Since(start)
		return result
	}

	// Parent-tracking table lives next to the root page's archive.db. Cross-
	// sync continuity: links we resolved on previous runs survive even if a
	// page later disappears from the source HTML.
	linkDB, err := openLinksDB(rootDir)
	if err != nil {
		result.Duration = time.Since(start)
		return result
	}
	defer linkDB.Close()

	if err := recordLink(linkDB, page.URL, ""); err != nil {
		// Non-fatal: parent tracking is best-effort.
		_ = err
	}

	rootContent := readLatestSnapshot(rootDir, rootDB, page.URL)
	if len(rootContent) == 0 {
		result.Duration = time.Since(start)
		return result
	}

	// BFS state. queue holds (url, parentURL) pairs for the current level.
	type item struct {
		url, parent string
	}
	rootBase, err := url.Parse(page.URL)
	if err != nil {
		result.Duration = time.Since(start)
		return result
	}

	seen := map[string]struct{}{page.URL: {}}
	totalFetches := 1 // root page counts toward the cap

	// Seed level 1 from the root page's HTML.
	level1Links, _ := ExtractWikiLinks(rootContent, rootBase)
	var queue []item
	added := 0
	for _, lk := range level1Links {
		if _, dup := seen[lk]; dup {
			result.RelatedSkipped++
			continue
		}
		if added >= maxLinksPerParent {
			result.RelatedSkipped++
			continue
		}
		seen[lk] = struct{}{}
		queue = append(queue, item{url: lk, parent: page.URL})
		added++
	}

	for level := 1; level <= depth && len(queue) > 0; level++ {
		var next []item
		for _, it := range queue {
			if totalFetches >= maxTotalFetches {
				result.RelatedSkipped++
				continue
			}
			time.Sleep(crawlPolitenessGap)
			meta, action, content := fetchRelated(it.url, storageBase, linkDB, it.parent)
			totalFetches++
			if action == "archived" {
				result.RelatedFetches++
				if meta != nil {
					result.Size += meta.Size
				}
			}
			// Continue walking even on "unchanged"/"skipped" — we still want
			// to expand links from those pages within the depth budget.
			if level >= depth || len(content) == 0 {
				continue
			}
			childBase, err := url.Parse(it.url)
			if err != nil {
				continue
			}
			childLinks, _ := ExtractWikiLinks(content, childBase)
			added := 0
			for _, lk := range childLinks {
				if _, dup := seen[lk]; dup {
					result.RelatedSkipped++
					continue
				}
				if added >= maxLinksPerParent {
					result.RelatedSkipped++
					continue
				}
				seen[lk] = struct{}{}
				next = append(next, item{url: lk, parent: it.url})
				added++
			}
		}
		queue = next
	}

	result.Duration = time.Since(start)
	return result
}

// fetchRelated archives one related page using the same per-slug layout as
// the root. Returns the metadata when freshly archived, the resolved
// action, and the bytes of the latest snapshot (read back from disk) so the
// BFS layer can extract child links without an extra HTTP round-trip.
func fetchRelated(pageURL, storageBase string, linkDB *sql.DB, parentURL string) (*web.SnapshotMetadata, string, []byte) {
	dir, db, err := openPageStore(deriveRelatedName(pageURL), storageBase)
	if err != nil {
		return nil, "skipped", nil
	}
	defer db.Close()

	meta, action, err := fetchIfChanged(pageURL, dir, db)
	if err != nil {
		return nil, "skipped", nil
	}
	if err := recordLink(linkDB, pageURL, parentURL); err != nil {
		// Best-effort.
		_ = err
	}
	content := readLatestSnapshot(dir, db, pageURL)
	return meta, action, content
}

// openPageStore creates the per-page storage layout under
// {storageBase}/wikipedia/{slug}/ and opens the archive.db there.
func openPageStore(displayName, storageBase string) (string, *sql.DB, error) {
	slug := storage.Slugify(displayName)
	pageDir := filepath.Join(storageBase, "wikipedia", slug)
	contentDir := filepath.Join(pageDir, "content")
	if err := os.MkdirAll(contentDir, 0o755); err != nil {
		return "", nil, err
	}
	dbPath := filepath.Join(pageDir, "archive.db")
	db, err := web.InitDB(dbPath)
	if err != nil {
		return "", nil, err
	}
	return contentDir, db, nil
}

// fetchIfChanged runs the existing "has-changed → fetch" flow and translates
// the outcome into an action string compatible with SyncResult.Action.
func fetchIfChanged(pageURL, contentDir string, db *sql.DB) (*web.SnapshotMetadata, string, error) {
	changed, err := web.HasChanged(pageURL, db)
	if err != nil {
		return nil, "skipped", err
	}
	if !changed {
		return nil, "unchanged", nil
	}
	meta, err := web.Fetch(pageURL, contentDir, db)
	if err != nil {
		return nil, "skipped", err
	}
	return meta, "archived", nil
}

// readLatestSnapshot returns the bytes of the most recently archived
// snapshot for pageURL, by querying the snapshots table for the latest
// content_file. Empty result on any error — callers degrade gracefully.
func readLatestSnapshot(contentDir string, db *sql.DB, pageURL string) []byte {
	var contentFile string
	row := db.QueryRow(`
		SELECT content_file FROM snapshots
		WHERE url = ?
		ORDER BY fetched_at DESC
		LIMIT 1
	`, pageURL)
	if err := row.Scan(&contentFile); err != nil {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(contentDir, contentFile))
	if err != nil {
		return nil
	}
	return data
}

// deriveRelatedName makes a human-readable display name from a Wikipedia
// article URL, used as the slug source for the per-page storage directory.
// Falls back to the raw URL if the path can't be decoded.
func deriveRelatedName(pageURL string) string {
	u, err := url.Parse(pageURL)
	if err != nil {
		return pageURL
	}
	title := u.Path
	if i := strings.LastIndex(title, "/"); i >= 0 {
		title = title[i+1:]
	}
	if decoded, err := url.PathUnescape(title); err == nil {
		title = decoded
	}
	title = strings.ReplaceAll(title, "_", " ")
	if title == "" {
		return pageURL
	}
	return title
}

// openLinksDB opens (or creates) the wiki_links table next to the root
// page's archive.db. The table tracks parent-of relationships across syncs.
func openLinksDB(rootContentDir string) (*sql.DB, error) {
	// rootContentDir is .../wikipedia/{slug}/content; the links DB lives in
	// the parent directory alongside archive.db.
	pageDir := filepath.Dir(rootContentDir)
	dbPath := filepath.Join(pageDir, "wiki_links.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS wiki_links (
			url        TEXT PRIMARY KEY,
			parent_url TEXT,
			fetched_at INTEGER
		);
	`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func recordLink(db *sql.DB, pageURL, parentURL string) error {
	_, err := db.Exec(`
		INSERT INTO wiki_links (url, parent_url, fetched_at)
		VALUES (?, ?, ?)
		ON CONFLICT(url) DO UPDATE SET
			parent_url = excluded.parent_url,
			fetched_at = excluded.fetched_at
	`, pageURL, parentURL, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("recording link: %w", err)
	}
	return nil
}
