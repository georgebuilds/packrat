package ipfs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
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
)

// httpClient bounds the connect/header phase rather than the entire transfer:
// IPFS payloads can stream for a long time, but if a gateway is wedged we
// want to fail fast. Body reads are unbounded; callers control overall
// duration via context.
var httpClient = &http.Client{
	Timeout: 0,
	Transport: &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	},
}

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
// On success Download returns the destination directory and the byte count
// written so callers don't have to recompute the path or re-stat the file.
//
// TODO(phase2): handle directory CIDs (currently saved as a single flat file).
func Download(snapshotURL, storageBase string) (destDir string, size int64, err error) {
	cid, err := extractCID(snapshotURL)
	if err != nil {
		return "", 0, &IPFSError{Op: "parse-cid", SnapshotURL: snapshotURL, Err: err}
	}

	destDir, err = storage.SnapshotPath(storageBase, snapshotURL)
	if err != nil {
		return "", 0, &IPFSError{Op: "download", SnapshotURL: snapshotURL, Err: err}
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return destDir, 0, &IPFSError{Op: "download", SnapshotURL: snapshotURL,
			Err: fmt.Errorf("cannot create snapshot dir: %w", err)}
	}

	contentPath := filepath.Join(destDir, "content")
	metaPath := filepath.Join(destDir, "metadata.json")
	if fi, err := os.Stat(contentPath); err == nil {
		// Already present — return existing size if metadata is readable,
		// otherwise fall back to the on-disk file size.
		if n := readMetaSize(metaPath); n > 0 {
			return destDir, n, nil
		}
		return destDir, fi.Size(), nil
	}

	body, gatewayUsed, err := fetchContent(cid)
	if err != nil {
		return destDir, 0, &IPFSError{Op: "download", SnapshotURL: snapshotURL, Err: err}
	}
	defer body.Close()

	// Stream to a temp file beside the final path, then atomically rename.
	workDir, err := os.MkdirTemp(destDir, ".download-*")
	if err != nil {
		return destDir, 0, &IPFSError{Op: "write", SnapshotURL: snapshotURL, Err: err}
	}
	defer os.RemoveAll(workDir)
	tempPath := filepath.Join(workDir, "content")
	f, err := os.Create(tempPath)
	if err != nil {
		return destDir, 0, &IPFSError{Op: "write", SnapshotURL: snapshotURL,
			Err: fmt.Errorf("cannot create content file: %w", err)}
	}

	n, copyErr := io.Copy(f, body)
	closeErr := f.Close()
	if copyErr != nil {
		return destDir, 0, &IPFSError{Op: "write", SnapshotURL: snapshotURL,
			Err: fmt.Errorf("streaming download: %w", copyErr)}
	}
	if closeErr != nil {
		return destDir, 0, &IPFSError{Op: "write", SnapshotURL: snapshotURL,
			Err: fmt.Errorf("closing content file: %w", closeErr)}
	}

	// Write metadata BEFORE renaming the content into place. If meta-write
	// fails we abort and clean up the temp content. If the rename succeeds
	// after metadata is written, both files are in place. If publication is
	// interrupted first, the missing content lets a subsequent sync retry.
	meta := snapshotMeta{
		URL:         snapshotURL,
		CID:         cid,
		FetchedAt:   time.Now().UTC(),
		Size:        n,
		GatewayUsed: gatewayUsed,
	}
	size = n
	err = storage.WithFileLock(filepath.Join(destDir, ".publish.lock"), "snapshot", func() error {
		if existing, err := os.Stat(contentPath); err == nil {
			size = existing.Size()
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := writeMeta(metaPath, meta); err != nil {
			return fmt.Errorf("metadata write: %w", err)
		}
		if err := os.Rename(tempPath, contentPath); err != nil {
			return fmt.Errorf("finalising content file: %w", err)
		}
		return nil
	})
	if err != nil {
		return destDir, 0, &IPFSError{Op: "write", SnapshotURL: snapshotURL, Err: err}
	}
	return destDir, size, nil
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
		if destDir, pathErr := storage.SnapshotPath(m.Settings.StorageBase, snap.URL); pathErr == nil {
			if _, statErr := os.Stat(filepath.Join(destDir, "content")); statErr == nil {
				r.Action = "skipped"
				r.Duration = time.Since(start)
				results = append(results, r)
				continue
			}
		}

		destDir, size, err := Download(snap.URL, m.Settings.StorageBase)
		if err != nil {
			r.Action = "error"
			r.Error = err
			r.Duration = time.Since(start)
			results = append(results, r)
			continue
		}

		r.Size = size
		// Defensive fallback: if Download didn't surface a size (shouldn't
		// happen on the success path), read it from the metadata file.
		if r.Size == 0 && destDir != "" {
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
//
// IMPORTANT: url.Parse lowercases u.Host, but CIDv0 ("Qm…") is mixed-case
// base58 — lowercasing corrupts the CID. For ipfs:// URLs we therefore strip
// the scheme manually from the raw string.
func extractCID(snapshotURL string) (string, error) {
	if strings.HasPrefix(snapshotURL, "ipfs://") {
		rest := strings.TrimPrefix(snapshotURL, "ipfs://")
		cid := strings.SplitN(rest, "/", 2)[0]
		if cid == "" {
			return "", fmt.Errorf("empty CID in ipfs:// URL")
		}
		if _, err := storage.SafeSegment(cid); err != nil {
			return "", fmt.Errorf("invalid CID %q: %w", cid, err)
		}
		return cid, nil
	}

	// HTTP gateway form. The CID lives in the path, which url.Parse leaves
	// case-preserved, so it's safe to use here.
	u, err := url.Parse(snapshotURL)
	if err != nil {
		return "", err
	}
	if idx := strings.Index(u.Path, "/ipfs/"); idx != -1 {
		cid := u.Path[idx+len("/ipfs/"):]
		cid = strings.SplitN(cid, "/", 2)[0]
		if cid != "" {
			if _, err := storage.SafeSegment(cid); err != nil {
				return "", fmt.Errorf("invalid CID %q: %w", cid, err)
			}
			return cid, nil
		}
	}

	return "", fmt.Errorf("cannot extract CID from URL: %q", snapshotURL)
}

// fetchContent tries the local IPFS daemon gateway first, then falls back to
// the public gateway. Returns the response body (caller must close) and which
// gateway was used ("local" | "public"). On total failure the returned error
// includes both the local-daemon and public-gateway error messages so users
// can diagnose either side.
func fetchContent(cid string) (io.ReadCloser, string, error) {
	ctx := context.Background()

	var localErrMsg string
	localURL := fmt.Sprintf("%s/ipfs/%s", localDaemonGateway, cid)
	if localReq, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, localURL, nil); reqErr != nil {
		localErrMsg = fmt.Sprintf("building local-daemon request: %v", reqErr)
	} else if resp, err := httpClient.Do(localReq); err == nil {
		if resp.StatusCode == http.StatusOK {
			return resp.Body, "local", nil
		}
		localErrMsg = fmt.Sprintf("local daemon returned HTTP %d", resp.StatusCode)
		resp.Body.Close()
	} else {
		localErrMsg = fmt.Sprintf("local daemon unreachable: %v", err)
	}

	publicURL := fmt.Sprintf("%s/ipfs/%s", publicGateway, cid)
	publicReq, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, publicURL, nil)
	if reqErr != nil {
		return nil, "", fmt.Errorf("%s; building public-gateway request: %w", localErrMsg, reqErr)
	}
	resp, err := httpClient.Do(publicReq)
	if err != nil {
		return nil, "", fmt.Errorf("%s; public gateway unreachable: %w", localErrMsg, err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, "", fmt.Errorf("%s; public gateway returned HTTP %d for CID %s",
			localErrMsg, resp.StatusCode, cid)
	}
	return resp.Body, "public", nil
}

func writeMeta(path string, meta snapshotMeta) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	encodeErr := enc.Encode(meta)
	closeErr := f.Close()
	if encodeErr != nil {
		return encodeErr
	}
	return closeErr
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
