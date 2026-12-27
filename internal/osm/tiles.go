package osm

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type TileStyle string

const (
	StyleDarkMatter TileStyle = "dark"
	StylePositron   TileStyle = "light"
	StyleToner      TileStyle = "toner"
	StyleOSM        TileStyle = "osm"
)

var tileURLTemplates = map[TileStyle]string{
	StyleDarkMatter: "https://basemaps.cartocdn.com/dark_all/%d/%d/%d@2x.png",
	StylePositron:   "https://basemaps.cartocdn.com/light_all/%d/%d/%d@2x.png",
	StyleToner:      "https://tiles.stadiamaps.com/tiles/stamen_toner/%d/%d/%d@2x.png",
	StyleOSM:        "https://tile.openstreetmap.org/%d/%d/%d.png",
}

// httpClient is the package-wide HTTP client used for OSM/tile/Geofabrik
// /Nominatim calls. Bounded dial + response-header timeouts keep the UI
// responsive without aborting long downloads (which use the same transport).
var httpClient = &http.Client{
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	},
}

// Windows cannot replace a tile while an os.Open handle is reading it.
// TileCache instances can share a directory, so coordinate in-process readers
// and replacements across instances.
var tileCacheFiles sync.RWMutex

type TileCache struct {
	baseDir     string
	userAgent   string
	styleMu     sync.RWMutex
	style       TileStyle
	lastFetch   time.Time
	rateLimitMu sync.Mutex
}

// NewTileCache creates a tile cache at the given directory, defaulting to OSM style.
func NewTileCache(baseDir string) *TileCache {
	return &TileCache{
		baseDir:   baseDir,
		userAgent: "Packrat/1.0 (OSM archival tool; github.com/georgebuilds/packrat)",
		style:     StyleOSM,
	}
}

// SetStyle switches the active tile style.
func (tc *TileCache) SetStyle(style TileStyle) {
	tc.styleMu.Lock()
	tc.style = style
	tc.styleMu.Unlock()
}

// Style returns the current tile style.
func (tc *TileCache) Style() TileStyle {
	tc.styleMu.RLock()
	defer tc.styleMu.RUnlock()
	return tc.style
}

func tileURL(style TileStyle, z, x, y int) string {
	return fmt.Sprintf(tileURLTemplates[style], z, x, y)
}

func (tc *TileCache) tilePath(style TileStyle, z, x, y int) string {
	return filepath.Join(tc.baseDir, string(style), fmt.Sprintf("%d/%d/%d.png", z, x, y))
}

// Get fetches a tile, using on-disk cache when available (no network delay).
func (tc *TileCache) Get(z, x, y int) (image.Image, error) {
	return tc.GetCtx(context.Background(), z, x, y)
}

// GetCtx fetches a tile with cancellation support.
func (tc *TileCache) GetCtx(ctx context.Context, z, x, y int) (image.Image, error) {
	style := tc.Style()
	cachePath := tc.tilePath(style, z, x, y)
	if img, err := tc.loadCached(cachePath); err == nil {
		return img, nil
	}
	return tc.fetchAndCache(ctx, style, z, x, y)
}

// fetchAndCache downloads a tile, rate-limiting only actual network requests.
func (tc *TileCache) fetchAndCache(ctx context.Context, style TileStyle, z, x, y int) (image.Image, error) {
	// Serialize network requests to respect tile server rate limits (~2 req/s).
	tc.rateLimitMu.Lock()
	elapsed := time.Since(tc.lastFetch)
	if elapsed < 500*time.Millisecond {
		wait := 500*time.Millisecond - elapsed
		select {
		case <-ctx.Done():
			tc.rateLimitMu.Unlock()
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	tc.lastFetch = time.Now()
	tc.rateLimitMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, "GET", tileURL(style, z, x, y), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", tc.userAgent)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("tile server returned %d", resp.StatusCode)
	}

	img, err := png.Decode(resp.Body)
	if err != nil {
		return nil, err
	}

	tc.saveToCache(tc.tilePath(style, z, x, y), img)
	return img, nil
}

func (tc *TileCache) loadCached(path string) (image.Image, error) {
	tileCacheFiles.RLock()
	defer tileCacheFiles.RUnlock()

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

func (tc *TileCache) saveToCache(path string, img image.Image) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tile-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	encodeErr := png.Encode(tmp, img)
	closeErr := tmp.Close()
	if encodeErr != nil {
		_ = os.Remove(tmpPath)
		return encodeErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return closeErr
	}
	tileCacheFiles.Lock()
	err = os.Rename(tmpPath, path)
	tileCacheFiles.Unlock()
	if err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// GetGrid fetches a gridSize×gridSize grid. Cached tiles load instantly in
// parallel; uncached tiles are fetched concurrently (rate-limited via mutex).
func (tc *TileCache) GetGrid(ctx context.Context, z, centerX, centerY, gridSize int) ([][]image.Image, error) {
	return tc.GetGridWithProgress(ctx, z, centerX, centerY, gridSize, nil)
}

// GetGridWithProgress fetches a gridSize×gridSize grid and reports per-tile
// progress to ch (may be nil). Cached tiles complete instantly; uncached tiles
// are fetched concurrently subject to the rate-limit mutex. The context cancels
// in-flight fetches so the UI can drop stale work when the user pans/zooms.
func (tc *TileCache) GetGridWithProgress(ctx context.Context, z, centerX, centerY, gridSize int, progress chan<- [2]int) ([][]image.Image, error) {
	if gridSize <= 0 {
		return nil, fmt.Errorf("invalid grid size %d: must be positive", gridSize)
	}
	style := tc.Style()
	offset := gridSize / 2
	grid := make([][]image.Image, gridSize)
	for i := range grid {
		grid[i] = make([]image.Image, gridSize)
	}
	total := gridSize * gridSize

	type pos struct{ row, col, tx, ty int }
	var uncached []pos
	var mu sync.Mutex
	var loaded int64

	sendProgress := func() {
		if progress == nil {
			return
		}
		n := atomic.AddInt64(&loaded, 1)
		select {
		case progress <- [2]int{int(n), total}:
		case <-ctx.Done():
		}
	}

	// First pass: instant cache hits.
	for r := 0; r < gridSize; r++ {
		dy := r - offset
		for c := 0; c < gridSize; c++ {
			dx := c - offset
			cachePath := tc.tilePath(style, z, centerX+dx, centerY+dy)
			if img, err := tc.loadCached(cachePath); err == nil {
				grid[r][c] = img
				sendProgress()
			} else {
				uncached = append(uncached, pos{r, c, centerX + dx, centerY + dy})
			}
		}
	}

	// Second pass: concurrent network fetches.
	var wg sync.WaitGroup
	for _, p := range uncached {
		wg.Add(1)
		go func(p pos) {
			defer wg.Done()
			img, err := tc.fetchAndCache(ctx, style, z, p.tx, p.ty)
			if err == nil {
				mu.Lock()
				grid[p.row][p.col] = img
				mu.Unlock()
			}
			sendProgress()
		}(p)
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return grid, err
	}
	return grid, nil
}

// PreFetch fetches tiles one ring beyond gridSize in background goroutines.
func (tc *TileCache) PreFetch(ctx context.Context, z, centerX, centerY, gridSize int) {
	if gridSize <= 0 {
		return
	}
	outerOffset := gridSize/2 + 1
	for dy := -outerOffset; dy <= outerOffset; dy++ {
		for dx := -outerOffset; dx <= outerOffset; dx++ {
			go func(x, y int) {
				tc.GetCtx(ctx, z, x, y) //nolint:errcheck
			}(centerX+dx, centerY+dy)
		}
	}
}

// GetCachedGrid returns only tiles already on disk — no network calls.
func (tc *TileCache) GetCachedGrid(z, centerX, centerY, gridSize int) [][]image.Image {
	if gridSize <= 0 {
		return nil
	}
	style := tc.Style()
	offset := gridSize / 2
	grid := make([][]image.Image, gridSize)

	for r := 0; r < gridSize; r++ {
		dy := r - offset
		row := make([]image.Image, gridSize)
		for c := 0; c < gridSize; c++ {
			dx := c - offset
			cachePath := tc.tilePath(style, z, centerX+dx, centerY+dy)
			if img, err := tc.loadCached(cachePath); err == nil {
				row[c] = img
			}
		}
		grid[r] = row
	}

	return grid
}
