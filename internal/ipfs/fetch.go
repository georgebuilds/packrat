package ipfs

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/storage"
)

const (
	localDaemonGateway = "http://127.0.0.1:8080"
	publicGateway      = "https://ipfs.io"

	// 5-minute timeout: large IPFS payloads can be slow over public gateways.
	httpTimeout = 5 * time.Minute
)

var httpClient = &http.Client{Timeout: httpTimeout}

// ---------------------------------------------------------------------------
// Structured error type
// ---------------------------------------------------------------------------

// IPFSError records a failure for a specific snapshot and operation.
type IPFSError struct {
	Op          string // "download", "parse-cid", "check-daemon", "write"
	SnapshotURL string
	Err         error
}

func (e *IPFSError) Error() string {
	return fmt.Sprintf("ipfs %s failed for %s: %v", e.Op, e.SnapshotURL, e.Err)
}

func (e *IPFSError) Unwrap() error { return e.Err }

// ---------------------------------------------------------------------------
// Per-snapshot result
// ---------------------------------------------------------------------------

// SyncResult records what happened for one snapshot during a sync run.
type SyncResult struct {
	SnapshotURL string
	Name        string // user-friendly name from manifest
	Action      string // "downloaded", "skipped", "error"
	Error       error
	Duration    time.Duration
	Size        int64 // bytes downloaded (0 for skips)
}

// ---------------------------------------------------------------------------
// Metadata written alongside every downloaded snapshot
// ---------------------------------------------------------------------------

type snapshotMeta struct {
	URL         string    `json:"url"`
	CID         string    `json:"cid"`
	FetchedAt   time.Time `json:"fetched_at"`
	Size        int64     `json:"size"`
	GatewayUsed string    `json:"gateway_used"` // "local" | "public"
}

// ---------------------------------------------------------------------------
// Download
// ---------------------------------------------------------------------------

// Download fetches snapshotURL to the directory determined by
// storage.SnapshotPath. Content is stored at {dir}/content and a metadata
// file at {dir}/metadata.json.
//
// If {dir}/content already exists the download is skipped — IPFS content is
// immutable by CID so re-downloading is never necessary.
//
// TODO(phase2): handle directory CIDs (currently saved as a single flat file).
func Download(snapshotURL, storageBase string) error {
	cid, err := extractCID(snapshotURL)
	if err != nil {
		return &IPFSError{Op: "parse-cid", SnapshotURL: snapshotURL, Err: err}
	}

	destDir, err := storage.SnapshotPath(storageBase, snapshotURL)
	if err != nil {
		return &IPFSError{Op: "download", SnapshotURL: snapshotURL, Err: err}
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return &IPFSError{Op: "download", SnapshotURL: snapshotURL,
			Err: fmt.Errorf("cannot create snapshot dir: %w", err)}
	}

	contentPath := filepath.Join(destDir, "content")
	if _, err := os.Stat(contentPath); err == nil {
		return nil // already downloaded
	}

	body, gatewayUsed, err := fetchContent(cid)
	if err != nil {
		return &IPFSError{Op: "download", SnapshotURL: snapshotURL, Err: err}
	}
	defer body.Close()

	f, err := os.Create(contentPath)
	if err != nil {
		return &IPFSError{Op: "write", SnapshotURL: snapshotURL,
			Err: fmt.Errorf("cannot create content file: %w", err)}
	}

	n, copyErr := io.Copy(f, body)
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(contentPath)
		return &IPFSError{Op: "write", SnapshotURL: snapshotURL,
			Err: fmt.Errorf("streaming download: %w", copyErr)}
	}
	if closeErr != nil {
		os.Remove(contentPath)
		return &IPFSError{Op: "write", SnapshotURL: snapshotURL,
			Err: fmt.Errorf("closing content file: %w", closeErr)}
	}

	meta := snapshotMeta{
		URL:         snapshotURL,
		CID:         cid,
		FetchedAt:   time.Now().UTC(),
		Size:        n,
		GatewayUsed: gatewayUsed,
	}
	if err := writeMeta(filepath.Join(destDir, "metadata.json"), meta); err != nil {
		// Non-fatal: content is safe, just log via returned error context.
		return &IPFSError{Op: "write", SnapshotURL: snapshotURL,
			Err: fmt.Errorf("metadata write: %w", err)}
	}

	return nil
}

// ---------------------------------------------------------------------------
// Sync
// ---------------------------------------------------------------------------

// Sync loads the manifest from manifestPath and downloads all enabled
// snapshots that haven't been fetched yet.
func Sync(manifestPath string) ([]SyncResult, error) {
	m, err := config.LoadManifest(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("cannot load manifest %s: %w", manifestPath, err)
	}
	if m.Settings.StorageBase == "" {
		return nil, fmt.Errorf("manifest %s: settings.storage_base is not set", manifestPath)
	}

	var results []SyncResult
	for _, snap := range m.Snapshots {
		start := time.Now()
		r := SyncResult{
			SnapshotURL: snap.URL,
			Name:        snap.Name,
		}

		if !snap.Enabled {
			r.Action = "skipped"
			r.Duration = time.Since(start)
			results = append(results, r)
			continue
		}

		// Check whether content already exists before paying the path
		// computation cost — fast-path for the common case.
		destDir, pathErr := storage.SnapshotPath(m.Settings.StorageBase, snap.URL)
		if pathErr == nil {
			if _, statErr := os.Stat(filepath.Join(destDir, "content")); statErr == nil {
				r.Action = "skipped"
				r.Duration = time.Since(start)
				results = append(results, r)
				continue
			}
		}

		if err := Download(snap.URL, m.Settings.StorageBase); err != nil {
			r.Action = "error"
			r.Error = err
			r.Duration = time.Since(start)
			results = append(results, r)
			continue
		}

		// Read size from written metadata for the result.
		if destDir != "" {
			r.Size = readMetaSize(filepath.Join(destDir, "metadata.json"))
		}
		r.Action = "downloaded"
		r.Duration = time.Since(start)
		results = append(results, r)
	}

	return results, nil
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// extractCID parses snapshotURL and returns the raw CID string.
// Handles ipfs://CID and https://ipfs.io/ipfs/CID (or any /ipfs/ gateway path).
func extractCID(snapshotURL string) (string, error) {
	u, err := url.Parse(snapshotURL)
	if err != nil {
		return "", err
	}

	if u.Scheme == "ipfs" {
		if u.Host == "" {
			return "", fmt.Errorf("empty CID in ipfs:// URL")
		}
		return u.Host, nil
	}

	if idx := strings.Index(u.Path, "/ipfs/"); idx != -1 {
		cid := u.Path[idx+len("/ipfs/"):]
		cid = strings.SplitN(cid, "/", 2)[0]
		if cid != "" {
			return cid, nil
		}
	}

	return "", fmt.Errorf("cannot extract CID from URL: %q", snapshotURL)
}

// fetchContent tries the local IPFS daemon gateway first, then falls back to
// the public gateway. Returns the response body (caller must close) and which
// gateway was used ("local" | "public").
func fetchContent(cid string) (io.ReadCloser, string, error) {
	localURL := fmt.Sprintf("%s/ipfs/%s", localDaemonGateway, cid)
	if resp, err := httpClient.Get(localURL); err == nil {
		if resp.StatusCode == http.StatusOK {
			return resp.Body, "local", nil
		}
		resp.Body.Close()
	}

	publicURL := fmt.Sprintf("%s/ipfs/%s", publicGateway, cid)
	resp, err := httpClient.Get(publicURL)
	if err != nil {
		return nil, "", fmt.Errorf("public gateway unreachable: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, "", fmt.Errorf("public gateway returned HTTP %d for CID %s", resp.StatusCode, cid)
	}
	return resp.Body, "public", nil
}

func writeMeta(path string, meta snapshotMeta) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(meta)
}

func readMetaSize(path string) int64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	var m snapshotMeta
	if err := json.NewDecoder(f).Decode(&m); err != nil {
		return 0
	}
	return m.Size
}
