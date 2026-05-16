package web

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// httpClient is a bounded HTTP client used for all outbound fetches in this
// package. Default http.Client has no timeout, which would let a stalled
// server hang the snapshot loop indefinitely.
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

// userAgent identifies packrat to upstream servers. Wikipedia (and other
// MediaWiki sites) reject Go's default "Go-http-client/1.1" UA with a 403
// HTML page, which breaks HTML snapshotting. Kept verbatim in sync with
// internal/wiki/search.go's constant.
const userAgent = "packrat/0.1 (+https://github.com/georgebuilds/packrat)"

// fetchHTML issues a GET with packrat's User-Agent and an explicit
// Accept: text/html header, then enforces a 2xx response. The body is
// the caller's responsibility to close.
func fetchHTML(url string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d for %s", resp.StatusCode, url)
	}
	return resp, nil
}

// SnapshotMetadata describes a single fetched snapshot.
type SnapshotMetadata struct {
	URL         string
	FetchedAt   time.Time
	ContentHash string
	Size        int64
}

// InitDB opens (or creates) the SQLite database at dbPath and ensures the
// snapshots table and its indexes exist.
func InitDB(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS snapshots (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			url          TEXT    NOT NULL,
			fetched_at   INTEGER NOT NULL,
			content_hash TEXT    NOT NULL,
			content_file TEXT    NOT NULL,
			size         INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_url     ON snapshots(url);
		CREATE INDEX IF NOT EXISTS idx_fetched ON snapshots(fetched_at);
		CREATE INDEX IF NOT EXISTS idx_hash    ON snapshots(content_hash);
	`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Fetch downloads url, saves the body to destDir/<timestamp>-<rand>.html, and
// records metadata in db. The write is atomic (temp file → rename); if the
// DB insert fails after rename, the renamed file is removed to avoid orphans.
func Fetch(url, destDir string, db *sql.DB) (*SnapshotMetadata, error) {
	resp, err := fetchHTML(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	hash := sha256.New()
	tee := io.TeeReader(resp.Body, hash)

	suffix, err := randHex(8)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	timestamp := now.Unix()
	contentFile := fmt.Sprintf("%d-%s.html", now.UnixNano(), suffix)
	tempPath := filepath.Join(destDir, contentFile+".tmp")
	finalPath := filepath.Join(destDir, contentFile)

	f, err := os.Create(tempPath)
	if err != nil {
		return nil, err
	}

	size, copyErr := io.Copy(f, tee)
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(tempPath)
		return nil, copyErr
	}
	if closeErr != nil {
		os.Remove(tempPath)
		return nil, closeErr
	}

	if err := os.Rename(tempPath, finalPath); err != nil {
		os.Remove(tempPath)
		return nil, err
	}

	contentHash := fmt.Sprintf("%x", hash.Sum(nil))

	_, err = db.Exec(`
		INSERT INTO snapshots (url, fetched_at, content_hash, content_file, size)
		VALUES (?, ?, ?, ?, ?)
	`, url, timestamp, contentHash, contentFile, size)
	if err != nil {
		os.Remove(finalPath)
		return nil, err
	}

	return &SnapshotMetadata{
		URL:         url,
		FetchedAt:   time.Unix(timestamp, 0),
		ContentHash: contentHash,
		Size:        size,
	}, nil
}

// HasChanged returns true when url's current content hash differs from the
// most recently stored hash. Returns true (treat as changed) when no prior
// snapshot exists. A non-2xx response is reported as an error so callers
// skip the URL rather than archive an error page.
func HasChanged(url string, db *sql.DB) (bool, error) {
	var lastHash string
	err := db.QueryRow(`
		SELECT content_hash FROM snapshots
		WHERE url = ?
		ORDER BY fetched_at DESC
		LIMIT 1
	`, url).Scan(&lastHash)

	if err == sql.ErrNoRows {
		return true, nil
	}
	if err != nil {
		return false, err
	}

	resp, err := fetchHTML(url)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	h := sha256.New()
	if _, err := io.Copy(h, resp.Body); err != nil {
		return false, err
	}
	currentHash := fmt.Sprintf("%x", h.Sum(nil))

	return currentHash != lastHash, nil
}

func randHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
