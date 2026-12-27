package wiki

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/georgebuilds/packrat/internal/config"
)

func TestChangedSnapshotUsesOneResponse(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := requests.Add(1)
		fmt.Fprintf(w, "<html>response %d</html>", min(request, 2))
	}))
	defer server.Close()
	dir, db, err := openPageStore("example", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, want := range []int32{1, 2} {
		_, action, err := fetchIfChanged(server.URL, dir, db)
		if err != nil || action != "archived" {
			t.Fatalf("action=%q err=%v", action, err)
		}
		if got := requests.Load(); got != want {
			t.Fatalf("request count=%d, want %d", got, want)
		}
		if got := string(readLatestSnapshot(dir, db, server.URL)); got != fmt.Sprintf("<html>response %d</html>", want) {
			t.Fatalf("latest archive body=%q", got)
		}
	}
	meta, action, err := fetchIfChanged(server.URL, dir, db)
	if err != nil || action != "unchanged" || meta != nil || requests.Load() != 3 {
		t.Fatalf("unchanged response: metadata=%+v action=%q requests=%d err=%v", meta, action, requests.Load(), err)
	}

}

func TestSyncStoresDecodedSnapshotAndRejectsTruncatedGzip(t *testing.T) {
	const body = "<html>Packrat archive – 東京</html>"
	var payload bytes.Buffer
	compressor := gzip.NewWriter(&payload)
	if _, err := compressor.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := compressor.Close(); err != nil {
		t.Fatal(err)
	}
	var truncated atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		data := payload.Bytes()
		if truncated.Load() {
			data = data[:len(data)-8] // Omit the gzip footer after the decoded payload.
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()

	root := t.TempDir()
	manifestPath := filepath.Join(root, "packrat.toml")
	if err := config.WriteManifest(manifestPath, &config.Manifest{
		Settings:  config.Settings{StorageBase: root},
		WikiPages: []config.WikiPage{{Name: "Example", URL: server.URL, Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}
	results, err := Sync(manifestPath)
	if err != nil || len(results) != 1 || results[0].Error != nil || results[0].Action != "archived" || results[0].Size != int64(len(body)) {
		t.Fatalf("gzip sync = %+v, %v", results, err)
	}

	truncated.Store(true)
	results, err = Sync(manifestPath)
	if err != nil || len(results) != 1 || results[0].Error == nil {
		t.Fatalf("truncated gzip sync = %+v, %v", results, err)
	}

	dir, db, err := openPageStore("Example", root)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := string(readLatestSnapshot(dir, db, server.URL)); got != body {
		t.Fatalf("decoded snapshot = %q, want %q", got, body)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || !strings.HasSuffix(files[0].Name(), ".html") {
		t.Fatalf("archive must contain only the valid snapshot: %v, %v", files, err)
	}
}

func TestSyncRejectsEmptyStorageBase(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)

	manifestPath := filepath.Join(t.TempDir(), "packrat.toml")
	m := &config.Manifest{
		WikiPages: []config.WikiPage{
			{URL: ":", Name: "Go", Enabled: true},
		},
	}
	if err := config.WriteManifest(manifestPath, m); err != nil {
		t.Fatal(err)
	}

	_, err := Sync(manifestPath)
	if err == nil || !strings.Contains(err.Error(), "storage_base") {
		t.Fatalf("Sync() error = %v, want storage_base validation error", err)
	}
	if _, statErr := os.Stat(filepath.Join(cwd, "wikipedia")); !os.IsNotExist(statErr) {
		t.Fatalf("expected no wikipedia directory in cwd, stat err = %v", statErr)
	}
}
