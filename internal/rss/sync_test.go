package rss

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/mmcdole/gofeed"
)

func TestFeedWithoutItemGUIDs(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "feeds", "example")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	db, err := initFeedDB(filepath.Join(dir, "feed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec("INSERT INTO items(guid,title,url,content_hash,content_file,fetched_at) VALUES ('','Old','https://example.org/old','','old.html',0)")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<rss version="2.0"><channel><title>Test</title>
  <item><title>Old</title><link>https://example.org/old</link></item>
  <item><title>New</title><link>https://example.org/new</link></item>
  <item><title>Unlinked</title><description>Unique entry</description></item>
  <item><title>Unlinked</title><description>Another entry</description></item>
  </channel></rss>`)
	}))
	defer srv.Close()
	feed := config.Feed{Name: "Example", URL: srv.URL, Enabled: true}
	for _, want := range []int{3, 0} {
		r := syncFeed(feed, base, gofeed.NewParser())
		if r.Error != nil || r.NewItems != want {
			t.Fatalf("new=%d, want %d, err=%v", r.NewItems, want, r.Error)
		}
	}
	var rows int
	if err := db.QueryRow("SELECT COUNT(*) FROM items").Scan(&rows); err != nil || rows != 4 {
		t.Fatalf("rows=%d err=%v", rows, err)
	}
}

func TestLegacyUnlinkedItemMigratesWithoutDuplicate(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "feeds", "example")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	db, err := initFeedDB(filepath.Join(dir, "feed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("INSERT INTO items(guid,title,content_hash,content_file,fetched_at) VALUES ('','Unlinked',?,'old.html',0)", hashString("")); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<rss version="2.0"><channel><title>Test</title>
   <item><title>Unlinked</title><description>Original entry</description></item>
   <item><title>Unlinked</title><description>Second entry</description></item>
  </channel></rss>`)
	}))
	defer srv.Close()
	feed := config.Feed{Name: "Example", URL: srv.URL, Enabled: true}
	for _, want := range []int{1, 0} {
		result := syncFeed(feed, base, gofeed.NewParser())
		if result.Error != nil || result.NewItems != want {
			t.Fatalf("new=%d, want %d, err=%v", result.NewItems, want, result.Error)
		}
	}
	var guid string
	if err := db.QueryRow("SELECT guid FROM items WHERE content_file = 'old.html'").Scan(&guid); err != nil || guid == "" {
		t.Fatalf("legacy file not preserved and rekeyed: guid=%q err=%v", guid, err)
	}
}

func TestSyncRejectsEmptyStorageBase(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)

	manifestPath := filepath.Join(t.TempDir(), "packrat.toml")
	m := &config.Manifest{
		Feeds: []config.Feed{
			{URL: ":", Name: "Example", Enabled: true},
		},
	}
	if err := config.WriteManifest(manifestPath, m); err != nil {
		t.Fatal(err)
	}

	_, err := Sync(manifestPath)
	if err == nil || !strings.Contains(err.Error(), "storage_base") {
		t.Fatalf("Sync() error = %v, want storage_base validation error", err)
	}
	if _, statErr := os.Stat(filepath.Join(cwd, "feeds")); !os.IsNotExist(statErr) {
		t.Fatalf("expected no feeds directory in cwd, stat err = %v", statErr)
	}
}
