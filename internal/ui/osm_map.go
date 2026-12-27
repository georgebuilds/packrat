package ui

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/georgebuilds/packrat/internal/osm"
)

type mapMode int

const (
	modePan mapMode = iota
	modeDraw
	modeSearch
	modeSearchResults
	modeRegionLookup
	modeRegionConfirm
)

const mapGridSize = 5

// OSMMapModel is a self-contained Bubbletea model for interactive OSM region
// selection. It can run standalone (tea.NewProgram) or be embedded in the
// main app model (delegate via Update/View).
type OSMMapModel struct {
	// Exported — readable by parent after program ends
	Selection *osm.BoundingBox
	Done      bool
	Region    *osm.Region

	// View state
	centerLat float64
	centerLng float64
	zoom      int
	width     int
	height    int

	// Map rendering
	tileCache   *osm.TileCache
	rendered    string
	loading     bool
	tilesLoaded int
	tilesTotal  int

	// Selection
	mode          mapMode
	dragStart     *osm.LatLng
	estimatedSize int64

	// Colour mode (1=Original, 2=Dark, 3=HighContrast)
	colorMode osm.ColorMode

	// Search
	searchInput   textinput.Model
	searchResults []osm.GeoResult
	searchCursor  int
	searching     bool   // geocode in-flight
	jumpTarget    string // name of location being jumped to, cleared when tiles complete

	regionRequest uint64
	regionLoading bool
	regionMessage string

	// Cancellation for in-flight tile + prefetch goroutines. Holding an arrow
	// key fires one Update per repeat; without this, every fetch leaks until
	// it completes, swamping the rate limiter and the network.
	fetchCancel context.CancelFunc

	// Error state
	err error
}

// NewOSMMapModel creates a map model centred on (lat, lng) at the given zoom.
func NewOSMMapModel(lat, lng float64, zoom int) OSMMapModel {
	home, _ := os.UserHomeDir()
	cacheDir := filepath.Join(home, ".packrat", "tile-cache")

	ti := textinput.New()
	ti.Placeholder = "Search for a place..."
	ti.CharLimit = 100

	tc := osm.NewTileCache(cacheDir) // defaults to StyleOSM

	return OSMMapModel{
		centerLat:   lat,
		centerLng:   lng,
		zoom:        zoom,
		tileCache:   tc,
		colorMode:   osm.ColorDark,
		mode:        modePan,
		searchInput: ti,
		tilesTotal:  mapGridSize * mapGridSize,
	}
}

// WithDimensions sets terminal dimensions before Init() is called.
func (m OSMMapModel) WithDimensions(w, h int) OSMMapModel {
	m.width = w
	m.height = h - 10
	return m
}

// ---------------------------------------------------------------------------
// tea.Model interface
// ---------------------------------------------------------------------------

func (m OSMMapModel) Init() tea.Cmd {
	// Init can't mutate the model in place, so fall through to a fresh ctx.
	// startFetch is called on every key/resize, so cancellation kicks in as
	// soon as the user interacts.
	return m.fetchTiles(context.Background())
}

// startFetch normalises the centre coordinates, cancels any in-flight tile
// fetch, marks loading state, and issues a fresh fetch command.
//
// Cancelling first matters: every pan keystroke calls this; without it,
// holding an arrow key would spawn dozens of overlapping HTTP requests, each
// holding the global rate-limit mutex.
func (m OSMMapModel) startFetch() (OSMMapModel, tea.Cmd) {
	m.centerLng = osm.NormalizeLng(m.centerLng)
	m.centerLat = osm.ClampLat(m.centerLat)
	if m.fetchCancel != nil {
		m.fetchCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.fetchCancel = cancel
	m.loading = true
	m.tilesLoaded = 0
	return m, m.fetchTiles(ctx)
}

func (m OSMMapModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m = m.WithDimensions(msg.Width, msg.Height)
		return m.startFetch()

	case tea.KeyPressMsg:
		switch m.mode {
		case modeSearch:
			return m.updateSearch(msg)
		case modeSearchResults:
			return m.updateSearchResults(msg)
		case modeRegionLookup, modeRegionConfirm:
			return m.updateRegionLookup(msg)
		default:
			return m.updatePanDraw(msg)
		}

	case tilesCompleteMsg:
		m.rendered = msg.content
		m.loading = false
		m.jumpTarget = ""
		m.tilesLoaded = m.tilesTotal
		return m, nil

	case tileProgressMsg:
		m.loading = true
		m.tilesLoaded = msg.loaded
		m.tilesTotal = msg.total
		return m, pollProgress(msg.ch)

	case tilesErrorMsg:
		m.err = msg.err
		m.loading = false
		m.jumpTarget = ""
		return m, nil

	case regionLookupMsg:
		if m.mode != modeRegionLookup || msg.request != m.regionRequest {
			return m, nil
		}
		m.regionLoading = false
		if msg.err != nil {
			m.regionMessage = msg.err.Error()
			return m, nil
		}
		m.Region = msg.region
		m.mode = modeRegionConfirm
		return m, nil

	case geocodeResultsMsg:
		if m.mode != modeSearch || !m.searching {
			return m, nil
		}
		m.searching = false
		if msg.err != nil {
			m.err = msg.err
			m.mode = modePan
			return m, nil
		}
		m.searchResults = msg.results
		m.searchCursor = 0
		if len(msg.results) == 0 {
			m.mode = modePan
		} else {
			m.mode = modeSearchResults
		}
		return m, nil
	}

	return m.updateSearchInput(msg)
}

func (m OSMMapModel) updateSearchInput(msg tea.Msg) (OSMMapModel, tea.Cmd) {
	var cmd tea.Cmd
	if (m.mode == modeSearch && !m.searching) || (m.mode == modeRegionLookup && !m.regionLoading) {
		m.searchInput, cmd = m.searchInput.Update(msg)
	}
	return m, cmd
}

func (m OSMMapModel) updatePanDraw(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		if m.mode == modeDraw {
			m.mode = modePan
			m.Selection = nil
			m.dragStart = nil
			return m, nil
		}
		m.Done = true
		return m, tea.Quit

	case "up", "k":
		if m.mode == modeDraw {
			m.adjustSelection("north")
			return m, nil
		}
		m.centerLat += m.panStep()
		return m.startFetch()

	case "down", "j":
		if m.mode == modeDraw {
			m.adjustSelection("south")
			return m, nil
		}
		m.centerLat -= m.panStep()
		return m.startFetch()

	case "left", "h":
		if m.mode == modeDraw {
			m.adjustSelection("west")
			return m, nil
		}
		m.centerLng -= m.panStep()
		return m.startFetch()

	case "right", "l":
		if m.mode == modeDraw {
			m.adjustSelection("east")
			return m, nil
		}
		m.centerLng += m.panStep()
		return m.startFetch()

	case "+", "=":
		if m.zoom < 18 {
			m.zoom++
		}
		return m.startFetch()

	case "-", "_":
		if m.zoom > 1 {
			m.zoom--
		}
		return m.startFetch()

	case "space":
		if m.mode == modePan {
			m.mode = modeDraw
			m.dragStart = &osm.LatLng{Lat: m.centerLat, Lng: m.centerLng}
			delta := 0.05
			m.Selection = &osm.BoundingBox{
				MinLat: m.centerLat - delta,
				MinLng: m.centerLng - delta,
				MaxLat: m.centerLat + delta,
				MaxLng: m.centerLng + delta,
			}
			m.estimatedSize = osm.EstimateSize(*m.Selection)
		} else {
			m.mode = modePan
			m.Selection = nil
			m.dragStart = nil
		}
		return m, nil

	case "enter":
		if m.Selection != nil {
			return m.openRegionLookup()
		}
		return m, nil

	case "g":
		return m.openRegionLookup()

	case "/":
		m.mode = modeSearch
		cmd := m.searchInput.Focus()
		return m, cmd

	case "1":
		m.colorMode = osm.ColorOriginal
		return m.startFetch()
	case "2":
		m.colorMode = osm.ColorDark
		return m.startFetch()
	case "3":
		m.colorMode = osm.ColorHighContrast
		return m.startFetch()
	}

	return m, nil
}

type regionLookupMsg struct {
	request uint64
	region  *osm.Region
	err     error
}

func (m OSMMapModel) openRegionLookup() (OSMMapModel, tea.Cmd) {
	m.regionRequest++
	m.mode = modeRegionLookup
	m.Region = nil
	m.regionLoading = false
	m.regionMessage = ""
	m.searchInput.Placeholder = "Region name, e.g. Oklahoma"
	m.searchInput.Reset()
	cmd := m.searchInput.Focus()
	return m, cmd
}

func (m OSMMapModel) updateRegionLookup(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modePan
		m.Region = nil
		m.Selection = nil
		m.dragStart = nil
		m.searchInput.Placeholder = "Search for a place..."
		m.searchInput.Blur()
		return m, nil
	case "enter":
		if m.mode == modeRegionConfirm {
			m.Done = true
			return m, tea.Quit
		}
		if m.regionLoading {
			return m, nil
		}
		query := strings.TrimSpace(m.searchInput.Value())
		if query == "" {
			m.regionMessage = "Enter a region name."
			return m, nil
		}
		m.regionRequest++
		request := m.regionRequest
		m.regionLoading = true
		m.regionMessage = ""
		return m, func() tea.Msg {
			region, err := osm.FindRegion(query)
			return regionLookupMsg{request: request, region: region, err: err}
		}
	default:
		return m.updateSearchInput(msg)
	}
}

func (m OSMMapModel) updateSearch(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		query := m.searchInput.Value()
		m.searchInput.Reset()
		m.searching = true
		return m, m.performGeocode(query)
	case "esc":
		m.mode = modePan
		m.searchInput.Reset()
		m.searchInput.Blur()
		return m, nil
	default:
		return m.updateSearchInput(msg)
	}
}

func (m OSMMapModel) updateSearchResults(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if m.searchCursor > 0 {
			m.searchCursor--
		}
	case "down", "j":
		if m.searchCursor < len(m.searchResults)-1 {
			m.searchCursor++
		}
	case "enter":
		result := m.searchResults[m.searchCursor]
		m.centerLat = result.Lat
		m.centerLng = result.Lng
		m.jumpTarget = result.Name
		m.mode = modePan
		m.searchResults = nil
		return m.startFetch()
	case "esc", "q":
		m.mode = modePan
		m.searchResults = nil
	}
	return m, nil
}

func (m OSMMapModel) View() tea.View {
	return tea.NewView(m.viewContent())
}

func (m OSMMapModel) viewContent() string {
	if m.mode == modeRegionLookup {
		guidance := "Choose a downloadable Geofabrik region by name."
		if m.Selection != nil {
			guidance = "Drawn areas are previews. Choose a downloadable Geofabrik region by name."
		}
		if m.regionLoading {
			return guidance + "\nSearching the Geofabrik catalogue…\nEsc cancel"
		}
		return strings.Join([]string{guidance, m.searchInput.View(), m.regionMessage, "Enter search  │  Esc cancel"}, "\n")
	}
	if m.mode == modeRegionConfirm {
		return fmt.Sprintf("Downloadable Geofabrik region: %s\n%s\nEnter save  │  Esc cancel", m.Region.Name, m.Region.URL)
	}

	if m.err != nil {
		return fmt.Sprintf("Error loading tiles: %v\nPress q to exit", m.err)
	}

	switch m.mode {
	case modeSearch:
		mapPart := m.rendered
		if mapPart == "" {
			mapPart = m.viewLoading()
		}
		var bottomLine string
		if m.searching {
			bottomLine = lipgloss.NewStyle().
				Foreground(lipgloss.Color("208")).
				Render("⟳ Searching…")
		} else {
			bottomLine = "Search: " + m.searchInput.View()
		}
		return strings.Join([]string{mapPart, m.renderStatus(), bottomLine}, "\n")

	case modeSearchResults:
		panel := m.renderSearchPanel()
		totalH := m.height + 10
		if m.width > 0 && totalH > 0 {
			return lipgloss.Place(m.width, totalH, lipgloss.Center, lipgloss.Center, panel)
		}
		return panel
	}

	if m.rendered == "" {
		return m.viewLoading()
	}

	// Selection bounds are conveyed through the status bar (km² + estimated
	// download size); the underlying map is rendered as-is without an
	// overlay box so we don't smudge characters at the wrong tile offsets.
	return strings.Join([]string{
		m.rendered,
		m.renderStatus(),
		m.renderHints(),
	}, "\n")
}

func (m OSMMapModel) viewLoading() string {
	mascot := `
              ___
         __  /   \
        /  \/     |
       |  @ @  __ |
        \  ~  /  \|
         |   | \  \
         |___| /  /
          |  |/ _/
         _/  |  \
        /   /\   \
       /   /  \   \
      '---'    '---'`

	total := m.tilesTotal
	if total == 0 {
		total = mapGridSize * mapGridSize
	}
	loaded := m.tilesLoaded

	const barWidth = 30
	filled := 0
	if total > 0 {
		filled = (loaded * barWidth) / total
	}
	bar := strings.Repeat("█", filled) + strings.Repeat("░", barWidth-filled)
	percent := 0
	if total > 0 {
		percent = (loaded * 100) / total
	}
	progress := fmt.Sprintf("[%s] %d%% (%d/%d tiles)", bar, percent, loaded, total)

	messages := []string{
		"Fetching map tiles...",
		"Rendering the world...",
		"Caching for next time...",
		"Almost there...",
	}
	msgIdx := 0
	if loaded > 0 {
		msgIdx = (loaded / 3) % len(messages)
	}

	mascotStyled := lipgloss.NewStyle().
		Foreground(lipgloss.Color("208")).
		Render(mascot)

	title := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("208")).
		Render("PACKRAT")

	subtitle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("241")).
		Render(messages[msgIdx])

	progressStyled := lipgloss.NewStyle().
		Foreground(lipgloss.Color("39")).
		Render(progress)

	content := lipgloss.JoinVertical(lipgloss.Center,
		mascotStyled,
		"",
		title,
		subtitle,
		"",
		progressStyled,
	)

	if m.width > 0 && m.height > 0 {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
	}
	return content
}

// renderSearchPanel renders a centered floating results panel.
func (m OSMMapModel) renderSearchPanel() string {
	panelWidth := 64
	if m.width > 0 && m.width < panelWidth+4 {
		panelWidth = m.width - 4
	}

	header := lipgloss.NewStyle().
		Foreground(lipgloss.Color("208")).
		Bold(true).
		Render("Search Results")

	var rows []string
	for i, result := range m.searchResults {
		cursor := "  "
		nameStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("252"))
		coordStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("241")).PaddingLeft(4)

		if i == m.searchCursor {
			cursor = "▸ "
			nameStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("208")).Bold(true)
			coordStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("244")).PaddingLeft(4)
		}

		maxNameLen := panelWidth - 6
		name := truncRunes(result.Name, maxNameLen)

		rows = append(rows,
			nameStyle.Render(cursor+name),
			coordStyle.Render(fmt.Sprintf("%.4f°, %.4f°", result.Lat, result.Lng)),
		)
	}

	body := strings.Join(rows, "\n")
	footer := lipgloss.NewStyle().
		Foreground(lipgloss.Color("241")).
		Render("↑↓ navigate  │  Enter jump  │  Esc cancel")

	panel := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("208")).
		Background(lipgloss.Color("232")).
		Padding(1, 2).
		Width(panelWidth).
		Render(header + "\n\n" + body + "\n\n" + footer)

	return panel
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

func (m OSMMapModel) renderStatus() string {
	modeNames := map[osm.ColorMode]string{
		osm.ColorOriginal:     "Classic",
		osm.ColorDark:         "Dark",
		osm.ColorHighContrast: "Hi-Con",
	}

	parts := []string{
		fmt.Sprintf("%.4f°N %.4f°E", m.centerLat, m.centerLng),
		fmt.Sprintf("Zoom %d", m.zoom),
		fmt.Sprintf("Mode: %s", modeNames[m.colorMode]),
	}

	if m.loading {
		total := m.tilesTotal
		if total <= 0 {
			total = mapGridSize * mapGridSize
		}
		const bw = 10
		filled := (m.tilesLoaded * bw) / total
		if filled > bw {
			filled = bw
		}
		bar := strings.Repeat("█", filled) + strings.Repeat("░", bw-filled)
		label := "Loading"
		if m.jumpTarget != "" {
			label = truncRunes("Loading "+m.jumpTarget, 30)
		}
		parts = append(parts, fmt.Sprintf("⟳ %s [%s] %d/%d", label, bar, m.tilesLoaded, total))
	}

	if m.mode == modeDraw {
		parts = append(parts, "MODE: DRAW")
	}

	if m.Selection != nil {
		area := m.Selection.AreaKm2()
		parts = append(parts, fmt.Sprintf("%.1f km²", area))
		if m.estimatedSize > 0 {
			parts = append(parts, fmt.Sprintf("~%s", formatBytes(m.estimatedSize)))
		}
	}

	return lipgloss.NewStyle().
		Foreground(lipgloss.Color("241")).
		Render(strings.Join(parts, " │ "))
}

func (m OSMMapModel) renderHints() string {
	switch m.mode {
	case modeDraw:
		return "←→↑↓ adjust box  │  Space cancel  │  Enter find Geofabrik region"
	default:
		return "←→↑↓ pan  │  +/- zoom  │  Space draw  │  g add region  │  / search  │  1-3 mode  │  q quit"
	}
}

func (m OSMMapModel) panStep() float64 {
	return 360.0 / math.Pow(2, float64(m.zoom)) * 0.3
}

func (m *OSMMapModel) adjustSelection(direction string) {
	if m.Selection == nil && m.dragStart != nil {
		delta := 0.05
		m.Selection = &osm.BoundingBox{
			MinLat: m.dragStart.Lat - delta,
			MinLng: m.dragStart.Lng - delta,
			MaxLat: m.dragStart.Lat + delta,
			MaxLng: m.dragStart.Lng + delta,
		}
	}
	if m.Selection == nil {
		return
	}

	step := 0.01
	switch direction {
	case "north":
		m.Selection.MaxLat += step
	case "south":
		m.Selection.MinLat -= step
	case "east":
		m.Selection.MaxLng += step
	case "west":
		m.Selection.MinLng -= step
	}

	m.estimatedSize = osm.EstimateSize(*m.Selection)
}

// ---------------------------------------------------------------------------
// Async tile fetching
// ---------------------------------------------------------------------------

type tilesCompleteMsg struct{ content string }
type tilesErrorMsg struct{ err error }
type tileProgressMsg struct {
	loaded int
	total  int
	ch     chan [2]int
}
type geocodeResultsMsg struct {
	results []osm.GeoResult
	err     error
}

func pollProgress(ch chan [2]int) tea.Cmd {
	return func() tea.Msg {
		val, ok := <-ch
		if !ok {
			return nil
		}
		return tileProgressMsg{loaded: val[0], total: val[1], ch: ch}
	}
}

func (m OSMMapModel) fetchTiles(ctx context.Context) tea.Cmd {
	if m.width <= 0 || m.height <= 0 {
		return nil
	}
	lat, lng, zoom := m.centerLat, m.centerLng, m.zoom
	w, h := m.width, m.height
	tc := m.tileCache
	mode := m.colorMode

	progress := make(chan [2]int, mapGridSize*mapGridSize)

	return tea.Batch(
		func() tea.Msg {
			x, y := osm.LatLngToTile(lat, lng, zoom)

			cached := tc.GetCachedGrid(zoom, x, y, mapGridSize)
			allCached := len(cached) > 0
			for _, row := range cached {
				if len(row) == 0 {
					allCached = false
					break
				}
				for _, tile := range row {
					if tile == nil {
						allCached = false
						break
					}
				}
				if !allCached {
					break
				}
			}
			if allCached {
				close(progress)
				go tc.PreFetch(ctx, zoom, x, y, mapGridSize)
				return tilesCompleteMsg{content: osm.RenderGrid(cached, w, h, mode)}
			}

			grid, err := tc.GetGridWithProgress(ctx, zoom, x, y, mapGridSize, progress)
			close(progress)
			if err != nil {
				// Don't surface ctx.Canceled — that's our own cancellation
				// from a newer fetch superseding this one, not a real error.
				if ctx.Err() != nil {
					return nil
				}
				return tilesErrorMsg{err}
			}
			go tc.PreFetch(ctx, zoom, x, y, mapGridSize)
			return tilesCompleteMsg{content: osm.RenderGrid(grid, w, h, mode)}
		},
		pollProgress(progress),
	)
}

func (m OSMMapModel) performGeocode(query string) tea.Cmd {
	return func() tea.Msg {
		results, err := osm.Geocode(query)
		return geocodeResultsMsg{results, err}
	}
}
