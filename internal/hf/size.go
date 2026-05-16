package hf

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

// httpClient is the bounded HTTP client used for HuggingFace Hub metadata
// calls. Mirrors the wiki/osm pattern — default http.Client has no timeout
// and would happily hang the TUI forever on a stalled response.
var httpClient = &http.Client{
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	},
}

// apiBase is the HuggingFace Hub origin used by Tree. Overridable from tests
// (the production value never changes at runtime).
var apiBase = "https://huggingface.co"

// FileEntry is the subset of the HuggingFace Hub tree-API response we care
// about. Hub returns a per-file entry shaped like:
//
//	{ "type":"file", "path":"…", "size": <pointer-or-real-size>,
//	  "lfs": { "size": <real-size>, ... } }
//
// For LFS-tracked files Size is the in-tree pointer size (~130 B); the actual
// blob size lives in LFS.Size. EstimateSize accounts for both cases.
type FileEntry struct {
	Type string  `json:"type"`
	Path string  `json:"path"`
	Size int64   `json:"size"`
	LFS  *LFSRef `json:"lfs,omitempty"`
}

// LFSRef holds the LFS-pointer metadata for a single file entry.
type LFSRef struct {
	Size int64 `json:"size"`
}

// IsLFS reports whether this file is tracked by Git LFS (rather than stored
// inline in the git tree).
func (f FileEntry) IsLFS() bool { return f.LFS != nil }

// ActualSize returns the real on-disk size of the file: LFS.Size when the
// file is LFS-tracked (Size would otherwise be the ~130 B pointer), Size
// otherwise. Both branches are non-negative.
func (f FileEntry) ActualSize() int64 {
	if f.LFS != nil {
		return f.LFS.Size
	}
	return f.Size
}

// Tree fetches the recursive flat file list for {owner}/{name}@{revision}
// from the Hub tree API. revision is typically "main"; pass "" to default.
//
// Public models do not require auth. 404/401 are translated to clear,
// user-actionable errors so the TUI's add-flow can branch on the message.
func Tree(ctx context.Context, owner, name, revision string) ([]FileEntry, error) {
	if owner == "" || name == "" {
		return nil, fmt.Errorf("owner and name are required")
	}
	if revision == "" {
		revision = "main"
	}

	endpoint := fmt.Sprintf(
		"%s/api/models/%s/%s/tree/%s",
		apiBase,
		url.PathEscape(owner), url.PathEscape(name), url.PathEscape(revision),
	)
	endpoint += "?recursive=true"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Packrat/1.0 (HF model archival; github.com/georgebuilds/packrat)")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		// fall through
	case http.StatusNotFound:
		return nil, fmt.Errorf("model %s/%s not found on huggingface.co", owner, name)
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("model %s/%s is private or gated; only public models are supported", owner, name)
	default:
		return nil, fmt.Errorf("hf hub returned %s for %s/%s", resp.Status, owner, name)
	}

	var entries []FileEntry
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		return nil, fmt.Errorf("decoding hf hub response: %w", err)
	}

	// Filter to "file" entries only — the Hub also emits directory entries
	// when recursive=true is missing from older deployments. Defensive.
	out := entries[:0]
	for _, e := range entries {
		if e.Type == "" || e.Type == "file" {
			out = append(out, e)
		}
	}
	return out, nil
}

// EstimateSize sums the actual sizes of all entries (LFS blob size when
// tracked, plain Size otherwise) and reports how many of them are LFS-backed.
func EstimateSize(files []FileEntry) (totalBytes int64, lfsFiles int) {
	for _, f := range files {
		totalBytes += f.ActualSize()
		if f.IsLFS() {
			lfsFiles++
		}
	}
	return
}
