package osm

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/georgebuilds/packrat/internal/storage"
	_ "modernc.org/sqlite"
)

// Region describes one OSM extract to download.
type Region struct {
	Name      string
	MinLat    float64
	MinLng    float64
	MaxLat    float64
	MaxLng    float64
	Source    string // "geofabrik" or "custom"
	URL       string
	SizeBytes int64
}

// DownloadResult records what happened for one region during a sync run.
type DownloadResult struct {
	Region       Region
	Action       string // "downloaded", "up-to-date", "skipped"
	Error        error
	Duration     time.Duration
	BytesWritten int64
}

// InitDB opens (or creates) the SQLite metadata database for a region store.
func InitDB(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS regions (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			name          TEXT    UNIQUE NOT NULL,
			bbox_min_lat  REAL    NOT NULL,
			bbox_min_lng  REAL    NOT NULL,
			bbox_max_lat  REAL    NOT NULL,
			bbox_max_lng  REAL    NOT NULL,
			source        TEXT    NOT NULL,
			download_url  TEXT    NOT NULL,
			extract_file  TEXT    NOT NULL,
			downloaded_at INTEGER NOT NULL,
			size_bytes    INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_name ON regions(name);
	`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Download fetches an OSM PBF extract into destDir and records metadata in db.
// Returns "up-to-date" if the file is already present.
func Download(region Region, destDir string, db *sql.DB) (*DownloadResult, error) {
	start := time.Now()

	var existingFile string
	err := db.QueryRow("SELECT extract_file FROM regions WHERE name = ?", region.Name).Scan(&existingFile)
	if err == nil {
		if fileExists(filepath.Join(destDir, existingFile)) {
			return &DownloadResult{
				Region:   region,
				Action:   "up-to-date",
				Duration: time.Since(start),
			}, nil
		}
	}

	req, err := http.NewRequest("GET", region.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, region.URL)
	}

	extractFile := fmt.Sprintf("%s.osm.pbf", storage.Slugify(region.Name))
	tempPath := filepath.Join(destDir, extractFile+".tmp")
	finalPath := filepath.Join(destDir, extractFile)

	f, err := os.Create(tempPath)
	if err != nil {
		return nil, err
	}

	bytesWritten, copyErr := io.Copy(f, resp.Body)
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

	_, err = db.Exec(`
		INSERT OR REPLACE INTO regions
			(name, bbox_min_lat, bbox_min_lng, bbox_max_lat, bbox_max_lng,
			 source, download_url, extract_file, downloaded_at, size_bytes)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, region.Name, region.MinLat, region.MinLng, region.MaxLat, region.MaxLng,
		region.Source, region.URL, extractFile, time.Now().Unix(), bytesWritten)
	if err != nil {
		// Clean up the just-renamed file so we don't leave an orphan
		// without a matching DB row.
		os.Remove(finalPath)
		return nil, err
	}

	return &DownloadResult{
		Region:       region,
		Action:       "downloaded",
		Duration:     time.Since(start),
		BytesWritten: bytesWritten,
	}, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
