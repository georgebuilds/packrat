package rss

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
  </channel></rss>`)
	}))
	defer srv.Close()
	feed := config.Feed{Name: "Example", URL: srv.URL, Enabled: true}
	for _, want := range []int{2, 0} {
		r := syncFeed(feed, base, gofeed.NewParser())
		if r.Error != nil || r.NewItems != want {
			t.Fatalf("new=%d, want %d, err=%v", r.NewItems, want, r.Error)
		}
	}
	var rows int
	if err := db.QueryRow("SELECT COUNT(*) FROM items").Scan(&rows); err != nil || rows != 3 {
		t.Fatalf("rows=%d err=%v", rows, err)
	}
}
