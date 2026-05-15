package web

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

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

// Fetch downloads url, saves the body to destDir/<timestamp>.html, and
// records metadata in db. The write is atomic (temp file → rename).
func Fetch(url, destDir string, db *sql.DB) (*SnapshotMetadata, error) {
	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d for %s", resp.StatusCode, url)
	}

	hash := sha256.New()
	tee := io.TeeReader(resp.Body, hash)

	timestamp := time.Now().Unix()
	contentFile := fmt.Sprintf("%d.html", timestamp)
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
// snapshot exists.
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

	resp, err := http.Get(url)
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
