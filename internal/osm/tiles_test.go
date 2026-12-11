package osm

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"testing"
)

type tileRoundTripper func(*http.Request) (*http.Response, error)

func (f tileRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTileIsCachedUnderRequestedStyle(t *testing.T) {
	cache := NewTileCache(t.TempDir())
	var body bytes.Buffer
	if err := png.Encode(&body, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	start := cache.Style()
	const switched TileStyle = "switched"
	previous := httpClient
	t.Cleanup(func() { httpClient = previous })
	httpClient = &http.Client{Transport: tileRoundTripper(func(r *http.Request) (*http.Response, error) {
		cache.SetStyle(switched)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(&body)}, nil
	})}
	if _, err := cache.Get(2, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.loadCached(filepath.Join(cache.baseDir, string(start), "2", "1", "1.png")); err != nil {
		t.Fatalf("requested style was not cached: %v", err)
	}
	if _, err := cache.loadCached(filepath.Join(cache.baseDir, string(switched), "2", "1", "1.png")); err == nil {
		t.Fatal("in-flight request polluted the other style")
	}
}
