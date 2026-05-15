package osm

import (
	"fmt"
	"image"
	"image/png"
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

type TileCache struct {
	baseDir     string
	userAgent   string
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
	tc.style = style
}

// Style returns the current tile style.
func (tc *TileCache) Style() TileStyle {
	return tc.style
}

func (tc *TileCache) tileURL(z, x, y int) string {
	return fmt.Sprintf(tileURLTemplates[tc.style], z, x, y)
}

func (tc *TileCache) tilePath(z, x, y int) string {
	return filepath.Join(tc.baseDir, string(tc.style), fmt.Sprintf("%d/%d/%d.png", z, x, y))
}

// Get fetches a tile, using on-disk cache when available (no network delay).
func (tc *TileCache) Get(z, x, y int) (image.Image, error) {
	cachePath := tc.tilePath(z, x, y)
	if img, err := tc.loadCached(cachePath); err == nil {
		return img, nil
	}
	return tc.fetchAndCache(z, x, y)
}

// fetchAndCache downloads a tile, rate-limiting only actual network requests.
func (tc *TileCache) fetchAndCache(z, x, y int) (image.Image, error) {
	// Serialize network requests to respect tile server rate limits (~2 req/s).
	tc.rateLimitMu.Lock()
	elapsed := time.Since(tc.lastFetch)
	if elapsed < 500*time.Millisecond {
		time.Sleep(500*time.Millisecond - elapsed)
	}
	tc.lastFetch = time.Now()
	tc.rateLimitMu.Unlock()

	req, err := http.NewRequest("GET", tc.tileURL(z, x, y), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", tc.userAgent)

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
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

	tc.saveToCache(tc.tilePath(z, x, y), img)
	return img, nil
}

func (tc *TileCache) loadCached(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

func (tc *TileCache) saveToCache(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

// GetGrid fetches a gridSize×gridSize grid. Cached tiles load instantly in
// parallel; uncached tiles are fetched concurrently (rate-limited via mutex).
func (tc *TileCache) GetGrid(z, centerX, centerY, gridSize int) ([][]image.Image, error) {
	offset := gridSize / 2
	grid := make([][]image.Image, gridSize)
	for i := range grid {
		grid[i] = make([]image.Image, gridSize)
	}

	type pos struct{ row, col, tx, ty int }
	var uncached []pos
	var mu sync.Mutex

	// First pass: instant cache hits.
	for dy := -offset; dy <= offset; dy++ {
		for dx := -offset; dx <= offset; dx++ {
			r, c := dy+offset, dx+offset
			cachePath := tc.tilePath(z, centerX+dx, centerY+dy)
			if img, err := tc.loadCached(cachePath); err == nil {
				grid[r][c] = img
			} else {
				uncached = append(uncached, pos{r, c, centerX + dx, centerY + dy})
			}
		}
	}

	// Second pass: concurrent network fetches (rate-limited via mutex).
	var wg sync.WaitGroup
	for _, p := range uncached {
		wg.Add(1)
		go func(p pos) {
			defer wg.Done()
			img, err := tc.fetchAndCache(z, p.tx, p.ty)
			if err == nil {
				mu.Lock()
				grid[p.row][p.col] = img
				mu.Unlock()
			}
		}(p)
	}
	wg.Wait()

	return grid, nil
}

// GetGridWithProgress fetches a gridSize×gridSize grid and reports per-tile
// progress to ch. Cached tiles complete instantly; uncached tiles are fetched
// concurrently subject to the rate-limit mutex.
func (tc *TileCache) GetGridWithProgress(z, centerX, centerY, gridSize int, progress chan<- [2]int) ([][]image.Image, error) {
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
		if progress != nil {
			n := atomic.AddInt64(&loaded, 1)
			progress <- [2]int{int(n), total}
		}
	}

	// First pass: instant cache hits.
	for dy := -offset; dy <= offset; dy++ {
		for dx := -offset; dx <= offset; dx++ {
			r, c := dy+offset, dx+offset
			cachePath := tc.tilePath(z, centerX+dx, centerY+dy)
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
			img, err := tc.fetchAndCache(z, p.tx, p.ty)
			if err == nil {
				mu.Lock()
				grid[p.row][p.col] = img
				mu.Unlock()
			}
			sendProgress()
		}(p)
	}
	wg.Wait()

	return grid, nil
}

// PreFetch fetches tiles one ring beyond gridSize in background goroutines.
func (tc *TileCache) PreFetch(z, centerX, centerY, gridSize int) {
	outerOffset := gridSize/2 + 1
	for dy := -outerOffset; dy <= outerOffset; dy++ {
		for dx := -outerOffset; dx <= outerOffset; dx++ {
			go func(x, y int) {
				tc.Get(z, x, y) //nolint:errcheck
			}(centerX+dx, centerY+dy)
		}
	}
}

// GetCachedGrid returns only tiles already on disk — no network calls.
func (tc *TileCache) GetCachedGrid(z, centerX, centerY, gridSize int) [][]image.Image {
	offset := gridSize / 2
	grid := make([][]image.Image, gridSize)

	for dy := -offset; dy <= offset; dy++ {
		row := make([]image.Image, gridSize)
		for dx := -offset; dx <= offset; dx++ {
			cachePath := tc.tilePath(z, centerX+dx, centerY+dy)
			if img, err := tc.loadCached(cachePath); err == nil {
				row[dx+offset] = img
			}
		}
		grid[dy+offset] = row
	}

	return grid
}
