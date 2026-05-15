package osm

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/nfnt/resize"
)

type ColorMode int

const (
	ColorOriginal     ColorMode = iota // enhanced OSM colours
	ColorDark                          // HSL dark-theme remap
	ColorHighContrast                  // heavy contrast + saturation
)

// ProcessImage applies a colour mode to a tile for terminal display.
func ProcessImage(img image.Image, mode ColorMode) *image.RGBA {
	bounds := img.Bounds()
	processed := image.NewRGBA(bounds)

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			rf := float64(r >> 8)
			gf := float64(g >> 8)
			bf := float64(b >> 8)

			switch mode {
			case ColorDark:
				rf, gf, bf = darkRemap(rf, gf, bf)
			case ColorHighContrast:
				rf = contrastAdjust(rf, 1.5)
				gf = contrastAdjust(gf, 1.5)
				bf = contrastAdjust(bf, 1.5)
				rf, gf, bf = saturate(rf, gf, bf, 1.6)
			default:
				rf = contrastAdjust(rf, 1.3)
				gf = contrastAdjust(gf, 1.3)
				bf = contrastAdjust(bf, 1.3)
				rf, gf, bf = saturate(rf, gf, bf, 1.4)
			}

			processed.Set(x, y, color.RGBA{
				R: clampByte(rf),
				G: clampByte(gf),
				B: clampByte(bf),
				A: uint8(a >> 8),
			})
		}
	}

	return processed
}

// darkRemap converts a standard (light) OSM tile pixel into a dark-theme pixel.
// Light backgrounds invert to near-black; coloured features (water, parks,
// roads) are kept but darkened and saturated.
func darkRemap(r, g, b float64) (float64, float64, float64) {
	brightness := 0.299*r + 0.587*g + 0.114*b

	maxC := math.Max(r, math.Max(g, b))
	minC := math.Min(r, math.Min(g, b))
	sat := 0.0
	if maxC > 0 {
		sat = (maxC - minC) / maxC
	}

	// White / near-white background → near black
	if brightness > 200 && sat < 0.1 {
		inv := (255.0 - brightness) * 0.15
		return inv, inv, inv
	}

	// Light gray (secondary roads, building outlines) → subtle dark lines
	if brightness > 150 && sat < 0.15 {
		gray := (255.0 - brightness) * 0.4
		return gray, gray, gray
	}

	// Medium gray (text, borders, major roads) → visible on dark bg
	if brightness > 80 && brightness < 200 && sat < 0.2 {
		gray := brightness * 0.8
		return gray, gray, gray
	}

	// Coloured features: darken + boost saturation while preserving hue
	h, s, l := rgbToHSL(r, g, b)

	// Water (blue hue 180-260)
	if h > 180 && h < 260 && s > 0.1 {
		return hslToRGB(h, math.Min(s*1.5, 1.0), l*0.4)
	}

	// Parks / green (hue 60-180)
	if h > 60 && h < 180 && s > 0.1 {
		return hslToRGB(h, math.Min(s*1.3, 1.0), l*0.3)
	}

	// Highways / coloured roads (orange, red, yellow)
	if (h < 60 || h > 300) && s > 0.15 {
		return hslToRGB(h, math.Min(s*1.5, 1.0), math.Min(l*0.8, 0.7))
	}

	return r * 0.3, g * 0.3, b * 0.3
}

// ---------------------------------------------------------------------------
// HSL helpers
// ---------------------------------------------------------------------------

func rgbToHSL(r, g, b float64) (h, s, l float64) {
	r /= 255.0
	g /= 255.0
	b /= 255.0

	maxC := math.Max(r, math.Max(g, b))
	minC := math.Min(r, math.Min(g, b))
	l = (maxC + minC) / 2.0

	if maxC == minC {
		return 0, 0, l
	}

	d := maxC - minC
	if l > 0.5 {
		s = d / (2.0 - maxC - minC)
	} else {
		s = d / (maxC + minC)
	}

	switch maxC {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	case b:
		h = (r-g)/d + 4
	}
	h *= 60
	return h, s, l
}

func hslToRGB(h, s, l float64) (float64, float64, float64) {
	if s == 0 {
		v := l * 255.0
		return v, v, v
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	h /= 360.0
	return hueToRGB(p, q, h+1.0/3.0) * 255.0,
		hueToRGB(p, q, h) * 255.0,
		hueToRGB(p, q, h-1.0/3.0) * 255.0
}

func hueToRGB(p, q, t float64) float64 {
	if t < 0 {
		t++
	}
	if t > 1 {
		t--
	}
	switch {
	case t < 1.0/6.0:
		return p + (q-p)*6*t
	case t < 0.5:
		return q
	case t < 2.0/3.0:
		return p + (q-p)*(2.0/3.0-t)*6
	}
	return p
}

// ---------------------------------------------------------------------------
// Existing helpers
// ---------------------------------------------------------------------------

func contrastAdjust(value, factor float64) float64 {
	return ((value/255.0-0.5)*factor + 0.5) * 255.0
}

func saturate(r, g, b, factor float64) (float64, float64, float64) {
	gray := 0.2989*r + 0.5870*g + 0.1140*b
	return gray + (r-gray)*factor, gray + (g-gray)*factor, gray + (b-gray)*factor
}

func clampByte(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// UnsharpMask sharpens an image using a simple 3×3 unsharp mask.
func UnsharpMask(img *image.RGBA, amount float64) *image.RGBA {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	result := image.NewRGBA(bounds)

	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			cr, cg, cb, ca := img.At(x, y).RGBA()

			var sumR, sumG, sumB float64
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if dx == 0 && dy == 0 {
						continue
					}
					nr, ng, nb, _ := img.At(x+dx, y+dy).RGBA()
					sumR += float64(nr >> 8)
					sumG += float64(ng >> 8)
					sumB += float64(nb >> 8)
				}
			}

			result.Set(x, y, color.RGBA{
				R: clampByte(float64(cr>>8) + amount*(float64(cr>>8)-sumR/8.0)),
				G: clampByte(float64(cg>>8) + amount*(float64(cg>>8)-sumG/8.0)),
				B: clampByte(float64(cb>>8) + amount*(float64(cb>>8)-sumB/8.0)),
				A: uint8(ca >> 8),
			})
		}
	}

	return result
}

// RenderToTerminal converts an image to ANSI terminal output using Unicode
// half-block characters (▀), doubling vertical resolution.
func RenderToTerminal(img image.Image, termWidth, termHeight int, mode ColorMode) string {
	processed := ProcessImage(img, mode)

	resized := resize.Resize(
		uint(termWidth),
		uint(termHeight*2),
		processed,
		resize.Lanczos3,
	)

	sharpened := UnsharpMask(imageToRGBA(resized), 0.5)

	var buf strings.Builder
	buf.Grow(termWidth * termHeight * 40)

	for y := 0; y < termHeight; y++ {
		for x := 0; x < termWidth; x++ {
			buf.WriteString(pixelPairToANSI(sharpened.At(x, y*2), sharpened.At(x, y*2+1)))
		}
		buf.WriteString("\n")
	}

	return buf.String()
}

func imageToRGBA(img image.Image) *image.RGBA {
	bounds := img.Bounds()
	rgba := image.NewRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			rgba.Set(x, y, img.At(x, y))
		}
	}
	return rgba
}

func pixelPairToANSI(top, bottom color.Color) string {
	tr, tg, tb, _ := top.RGBA()
	br, bg, bb, _ := bottom.RGBA()

	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀\x1b[0m",
		uint8(tr>>8), uint8(tg>>8), uint8(tb>>8),
		uint8(br>>8), uint8(bg>>8), uint8(bb>>8))
}

// RenderGrid stitches a tile grid into one composite image and renders it.
func RenderGrid(grid [][]image.Image, termWidth, termHeight int, mode ColorMode) string {
	rows := len(grid)
	if rows == 0 {
		return "No tiles loaded"
	}
	cols := len(grid[0])
	if cols == 0 {
		return "No tiles loaded"
	}

	tileSize := 256
	for r := 0; r < rows && tileSize == 256; r++ {
		for c := 0; c < cols; c++ {
			if grid[r][c] != nil {
				tileSize = grid[r][c].Bounds().Dx()
				break
			}
		}
	}

	compositeW := cols * tileSize
	compositeH := rows * tileSize
	composite := image.NewRGBA(image.Rect(0, 0, compositeW, compositeH))

	for row := 0; row < rows; row++ {
		for col := 0; col < cols; col++ {
			tile := grid[row][col]
			if tile == nil {
				fillRect(composite, col*tileSize, row*tileSize, tileSize, tileSize,
					color.RGBA{30, 30, 30, 255})
				continue
			}
			drawImage(composite, tile, col*tileSize, row*tileSize)
		}
	}

	return RenderToTerminal(composite, termWidth, termHeight, mode)
}

// RenderWithSelection overlays a selection indicator on an already-rendered map.
func RenderWithSelection(baseMap string, bbox *BoundingBox, mapCenter LatLng, zoom int, termWidth, termHeight int) string {
	if bbox == nil {
		return baseMap
	}

	lines := strings.Split(baseMap, "\n")
	if len(lines) > 2 && len(lines[1]) > 20 {
		overlay := lipgloss.NewStyle().
			Foreground(lipgloss.Color("226")).
			Render("╔═══ SELECTION ═══╗")
		lines[1] = overlay + lines[1][20:]
	}

	return strings.Join(lines, "\n")
}

func fillRect(dst *image.RGBA, x, y, w, h int, c color.Color) {
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			dst.Set(x+dx, y+dy, c)
		}
	}
}

func drawImage(dst *image.RGBA, src image.Image, x, y int) {
	bounds := src.Bounds()
	for dy := bounds.Min.Y; dy < bounds.Max.Y; dy++ {
		for dx := bounds.Min.X; dx < bounds.Max.X; dx++ {
			dst.Set(x+dx, y+dy, src.At(dx, dy))
		}
	}
}
