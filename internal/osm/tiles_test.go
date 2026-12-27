package osm

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

func TestSaveToCacheAtomicUnderConcurrentReadWrite(t *testing.T) {
	cache := NewTileCache(t.TempDir())
	reader := NewTileCache(cache.baseDir)
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 2), G: uint8(y * 2), B: uint8(x ^ y), A: 255})
		}
	}
	path := cache.tilePath(StyleOSM, 3, 2, 1)
	if err := cache.saveToCache(path, img); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 8)

	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				if err := cache.saveToCache(path, img); err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
			}
		}()
	}
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				if _, err := reader.loadCached(path); err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
			}
		}()
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent cache read/write failed: %v", err)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".tile-") {
			t.Fatalf("leftover temp file in cache dir: %s", entry.Name())
		}
	}
}

func TestTileCacheGridSizeBounds(t *testing.T) {
	cache := NewTileCache(t.TempDir())
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	// Save the 2x2 grid around (10, 10) for offset = 2/2 = 1 -> dx, dy in {-1, 0}.
	for r := 0; r < 2; r++ {
		for c := 0; c < 2; c++ {
			p := cache.tilePath(StyleOSM, 2, 10+(c-1), 10+(r-1))
			if err := cache.saveToCache(p, img); err != nil {
				t.Fatal(err)
			}
		}
	}

	for _, bad := range []int{0, -1, -3} {
		if got := cache.GetCachedGrid(2, 10, 10, bad); got != nil {
			t.Fatalf("GetCachedGrid(gridSize=%d) = %v, want nil", bad, got)
		}
		if _, err := cache.GetGridWithProgress(context.Background(), 2, 10, 10, bad, nil); err == nil {
			t.Fatalf("GetGridWithProgress(gridSize=%d) error = nil, want error", bad)
		}
		cache.PreFetch(context.Background(), 2, 10, 10, bad)
	}

	cached := cache.GetCachedGrid(2, 10, 10, 2)
	if len(cached) != 2 || len(cached[0]) != 2 || len(cached[1]) != 2 {
		t.Fatalf("GetCachedGrid(2) shape = %dx%d", len(cached), len(cached[0]))
	}
	for r := 0; r < 2; r++ {
		for c := 0; c < 2; c++ {
			if cached[r][c] == nil {
				t.Fatalf("GetCachedGrid(2)[%d][%d] is nil", r, c)
			}
		}
	}

	progress := make(chan [2]int, 4)
	grid, err := cache.GetGridWithProgress(context.Background(), 2, 10, 10, 2, progress)
	if err != nil {
		t.Fatalf("GetGridWithProgress(2) error = %v", err)
	}
	if len(grid) != 2 || len(grid[0]) != 2 || len(grid[1]) != 2 {
		t.Fatalf("GetGridWithProgress(2) shape = %dx%d", len(grid), len(grid[0]))
	}
	for r := 0; r < 2; r++ {
		for c := 0; c < 2; c++ {
			if grid[r][c] == nil {
				t.Fatalf("GetGridWithProgress(2)[%d][%d] is nil", r, c)
			}
		}
	}
	if len(progress) != 4 {
		t.Fatalf("progress updates = %d, want 4", len(progress))
	}
}
