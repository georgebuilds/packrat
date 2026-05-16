package hf

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEstimateSize(t *testing.T) {
	tests := []struct {
		name       string
		files      []FileEntry
		wantBytes  int64
		wantLFSCnt int
	}{
		{
			name:      "empty",
			files:     nil,
			wantBytes: 0,
		},
		{
			name: "no LFS",
			files: []FileEntry{
				{Path: "README.md", Size: 200},
				{Path: "config.json", Size: 1024},
			},
			wantBytes:  1224,
			wantLFSCnt: 0,
		},
		{
			name: "all LFS — pointer Size is ignored",
			files: []FileEntry{
				{Path: "weights.safetensors", Size: 130, LFS: &LFSRef{Size: 5_000_000_000}},
				{Path: "tokenizer.bin", Size: 130, LFS: &LFSRef{Size: 50_000_000}},
			},
			wantBytes:  5_050_000_000,
			wantLFSCnt: 2,
		},
		{
			name: "mixed",
			files: []FileEntry{
				{Path: "README.md", Size: 1000},
				{Path: "model.bin", Size: 130, LFS: &LFSRef{Size: 1_500_000_000}},
				{Path: "config.json", Size: 500},
			},
			wantBytes:  1_500_001_500,
			wantLFSCnt: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotBytes, gotLFS := EstimateSize(tt.files)
			if gotBytes != tt.wantBytes {
				t.Errorf("totalBytes = %d, want %d", gotBytes, tt.wantBytes)
			}
			if gotLFS != tt.wantLFSCnt {
				t.Errorf("lfsFiles = %d, want %d", gotLFS, tt.wantLFSCnt)
			}
		})
	}
}

// TestTreeAgainstFakeHub locks the URL contract (path + query), the JSON
// shape we depend on, and the user-facing error messages for 404 and 401.
// The package's apiBase is briefly redirected at the test server so the
// production Tree code path is exercised end-to-end.
func TestTreeAgainstFakeHub(t *testing.T) {
	t.Run("recursive=true and decodes file list", func(t *testing.T) {
		var sawPath, sawQuery string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sawPath = r.URL.Path
			sawQuery = r.URL.RawQuery
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[
				{"type":"file","path":"README.md","size":42},
				{"type":"file","path":"model.bin","size":130,"lfs":{"size":1500000000}},
				{"type":"directory","path":"sub"}
			]`))
		}))
		defer srv.Close()
		withFakeHub(t, srv)

		files, err := Tree(context.Background(), "openai-community", "gpt2", "main")
		if err != nil {
			t.Fatalf("Tree: %v", err)
		}
		if want := "/api/models/openai-community/gpt2/tree/main"; sawPath != want {
			t.Errorf("path = %q, want %q", sawPath, want)
		}
		if sawQuery != "recursive=true" {
			t.Errorf("query = %q, want %q", sawQuery, "recursive=true")
		}
		// Directory entries are filtered out.
		if len(files) != 2 {
			t.Fatalf("file count = %d, want 2", len(files))
		}
		bytes, lfs := EstimateSize(files)
		if bytes != 1_500_000_042 {
			t.Errorf("bytes = %d, want 1_500_000_042", bytes)
		}
		if lfs != 1 {
			t.Errorf("lfs = %d, want 1", lfs)
		}
	})

	t.Run("default revision is main", func(t *testing.T) {
		var sawPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sawPath = r.URL.Path
			_, _ = w.Write([]byte(`[]`))
		}))
		defer srv.Close()
		withFakeHub(t, srv)

		if _, err := Tree(context.Background(), "o", "n", ""); err != nil {
			t.Fatalf("Tree: %v", err)
		}
		if !strings.HasSuffix(sawPath, "/tree/main") {
			t.Errorf("path = %q, want it to end in /tree/main", sawPath)
		}
	})

	t.Run("404 → not-found error message", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "{}", http.StatusNotFound)
		}))
		defer srv.Close()
		withFakeHub(t, srv)

		_, err := Tree(context.Background(), "no", "such", "main")
		if err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("Tree(404) = %v, want 'not found' error", err)
		}
	})

	t.Run("401 → private/gated error message", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "{}", http.StatusUnauthorized)
		}))
		defer srv.Close()
		withFakeHub(t, srv)

		_, err := Tree(context.Background(), "meta-llama", "private-model", "main")
		if err == nil || !strings.Contains(err.Error(), "private or gated") {
			t.Errorf("Tree(401) = %v, want 'private or gated' error", err)
		}
	})

	t.Run("empty owner/name short-circuits", func(t *testing.T) {
		_, err := Tree(context.Background(), "", "x", "main")
		if err == nil || !strings.Contains(err.Error(), "required") {
			t.Errorf("Tree(empty owner) = %v, want 'required' error", err)
		}
	})
}

// withFakeHub redirects apiBase to the given test server for the duration of
// the calling test. Restored on cleanup.
func withFakeHub(t *testing.T, srv *httptest.Server) {
	t.Helper()
	old := apiBase
	apiBase = srv.URL
	t.Cleanup(func() { apiBase = old })
}
