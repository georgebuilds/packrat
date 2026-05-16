package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/scheduler"
	"github.com/georgebuilds/packrat/internal/storage"
)

// ---------------------------------------------------------------------------
// State machine
// ---------------------------------------------------------------------------

type appState int

const (
	stateWelcome       appState = iota
	statePathSelect             // first-run: pick storage dir
	stateWorking                // async op in flight
	stateSuccess                // wizard complete
	stateScheduleSetup          // first-run: schedule prompt
	stateMenu                   // main hub
	stateRepoList               // repo list
	stateAddRepo                // add-repo form
	stateWikiList               // wikipedia pages list
	stateRSSList                // rss feeds list
	stateHFList                 // huggingface model list + add flow
	stateSync                   // sync in-progress / results
	stateOSMMap                 // interactive OSM region selector
	stateSettings               // settings screen
	stateSearch                 // global search overlay
)

// add-repo form field indexes
const (
	fieldURL      = 0
	fieldBranches = 1
	fieldLFS      = 2
	fieldCount    = 3
)

// main menu item indexes. Settings is separated from the source-type items by
// a horizontal rule (rendered in viewMenu, not represented in this enum).
const (
	menuItemRepos    = 0
	menuItemHF       = 1
	menuItemMaps     = 2
	menuItemWiki     = 3
	menuItemRSS      = 4
	menuItemSettings = 5
	menuItemCount    = 6
)

// Source-type emojis. Centralised so the menu, sync screen, and global
// search agree on which icon goes with which source type.
const (
	emojiRepos    = "📦"
	emojiMaps     = "🗺️"
	emojiWiki     = "📖"
	emojiRSS      = "📡"
	emojiSettings = "⚙️"
	emojiIPFS     = "🌐"
	emojiPackrat  = "🐀"
	emojiHF       = "🤗"
)

// ---------------------------------------------------------------------------
// Messages
// ---------------------------------------------------------------------------

type validatedMsg struct {
	resolvedPath string
	err          error
}

type finalizedMsg struct {
	manifestPath string
	err          error
}

type editorFinishedMsg struct{ err error }

type manifestReloadedMsg struct {
	manifest *config.Manifest
	err      error
}

type repoSavedMsg struct{ err error }

// ---------------------------------------------------------------------------
// Suggestion list (first-run wizard)
// ---------------------------------------------------------------------------

type suggestion struct {
	label string
	path  string
}

func buildSuggestions() []suggestion {
	home, _ := os.UserHomeDir()
	suggs := []suggestion{
		{label: "~/packrat-data  (default)", path: filepath.Join(home, "packrat-data")},
	}
	if _, err := os.Stat("/mnt/nas"); err == nil {
		suggs = append(suggs, suggestion{label: "/mnt/nas/packrat", path: "/mnt/nas/packrat"})
	}
	if _, err := os.Stat("/Volumes/Archive"); err == nil {
		suggs = append(suggs, suggestion{label: "/Volumes/Archive/packrat  (macOS)", path: "/Volumes/Archive/packrat"})
	}
	suggs = append(suggs, suggestion{label: "Custom path…", path: ""})
	return suggs
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

type model struct {
	// terminal dimensions
	width  int
	height int

	// wizard
	state       appState
	suggestions []suggestion
	selectedIdx int
	pathInput   textinput.Model
	errMsg      string
	storagePath string
	spinner     spinner.Model

	// post-setup
	manifestPath string
	manifest     *config.Manifest
	reloadDest   appState // state to transition to after manifest reload

	// main menu
	menuIdx     int
	menuMessage string // transient success message

	// repo list
	repoListIdx int

	// add-repo form
	// addInputs[2] (fieldLFS) is unused — the third field is a checkbox.
	// TODO: shrink the array once a wider refactor moves form layout off of indexed slices.
	addInputs  [fieldCount]textinput.Model
	addFocus   int
	addLFS     bool
	addEnabled bool

	// wiki list
	wikiList wikiListModel

	// rss list
	rssList rssListModel

	// huggingface model list + add flow
	hfList hfListModel

	// sync
	syncDone   bool
	syncResult syncCompleteMsg

	// OSM map selector
	osmMap OSMMapModel

	// settings
	settings       settingsModel
	scheduleCursor int    // wizard scheduling step cursor
	scheduleErr    string // surfaces a scheduler.Enable failure on the success screen

	// global search
	search       SearchModel
	searchReturn appState // state to restore on esc
}

func initialModel(runWizard bool) model {
	suggs := buildSuggestions()

	ti := textinput.New()
	ti.Placeholder = "Enter storage path…"
	ti.CharLimit = 256
	ti.Width = fallbackWidth - 10

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = styleAccent

	urlInput := textinput.New()
	urlInput.Placeholder = "https://github.com/owner/repo"
	urlInput.CharLimit = 512
	urlInput.Width = fallbackWidth - 10

	branchInput := textinput.New()
	branchInput.Placeholder = "main, develop  (blank = all)"
	branchInput.CharLimit = 256
	branchInput.Width = fallbackWidth - 10

	if suggs[0].path != "" {
		ti.SetValue(suggs[0].path)
	}

	var st appState
	if runWizard {
		st = stateWelcome
	} else {
		st = stateMenu
	}

	return model{
		state:       st,
		suggestions: suggs,
		selectedIdx: 0,
		pathInput:   ti,
		spinner:     sp,
		addInputs:   [fieldCount]textinput.Model{urlInput, branchInput, textinput.New()},
		addEnabled:  true,
		reloadDest:  stateMenu,
	}
}

// ---------------------------------------------------------------------------
// Terminal dimension helpers
// ---------------------------------------------------------------------------

func (m model) termW() int {
	if m.width > 0 {
		return m.width
	}
	return fallbackWidth
}

func (m model) termH() int {
	if m.height > 0 {
		return m.height
	}
	return 24
}

// contentW returns the usable text width inside the frame (border + padding).
// Border: 1 each side = 2. Padding: 3 each side = 6. Total overhead = 8.
func (m model) contentW() int {
	cw := m.termW() - 8
	if cw < 20 {
		return 20
	}
	return cw
}

// frame wraps content in a full-screen bordered panel.
// The panel fills the terminal leaving one row at the bottom for the hint bar.
//
// lipgloss Width/Height set the box dimensions (content + padding, excl border).
// Outer width  = Width + 2  → set Width  = termW - 2
// Outer height = Height + 2 → set Height = termH - 1 - 2 = termH - 3
func (m model) frame(content string) string {
	w := m.termW()
	h := m.termH()
	boxW := w - 2
	boxH := h - 3 // 1 hint row + 2 border rows
	if boxW < 10 {
		boxW = 10
	}
	if boxH < 3 {
		boxH = 3
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(colorBorder)).
		Padding(1, 3).
		Width(boxW).
		Height(boxH).
		Render(content)
}

// ---------------------------------------------------------------------------
// Init
// ---------------------------------------------------------------------------

func (m model) Init() tea.Cmd {
	if m.state == statePathSelect {
		return textinput.Blink
	}
	return nil
}

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "ctrl+c" {
		return m, tea.Quit
	}

	// Resize — update dimensions and input widths.
	if sz, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = sz.Width
		m.height = sz.Height
		inputW := m.contentW() - 4
		if inputW < 10 {
			inputW = 10
		}
		m.pathInput.Width = inputW
		m.addInputs[fieldURL].Width = inputW
		m.addInputs[fieldBranches].Width = inputW
		if m.state == stateOSMMap {
			updated, cmd := m.osmMap.Update(sz)
			if newMap, ok := updated.(OSMMapModel); ok {
				m.osmMap = newMap
			}
			return m, cmd
		}
		if m.state == stateWikiList {
			m.wikiList, _ = m.wikiList.Update(sz)
		}
		if m.state == stateHFList {
			m.hfList, _ = m.hfList.Update(sz)
		}
		return m, nil
	}

	if tick, ok := msg.(spinner.TickMsg); ok {
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(tick)
		return m, cmd
	}

	// Async results.
	switch msg := msg.(type) {
	case validatedMsg:
		if msg.err != nil {
			m.state = statePathSelect
			m.errMsg = msg.err.Error()
			return m, textinput.Blink
		}
		m.storagePath = msg.resolvedPath
		return m, finalizeSetup(msg.resolvedPath)

	case finalizedMsg:
		if msg.err != nil {
			m.state = statePathSelect
			m.errMsg = msg.err.Error()
			return m, textinput.Blink
		}
		m.manifestPath = msg.manifestPath
		m.state = stateSuccess
		return m, nil

	case editorFinishedMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
		}
		m.reloadDest = stateRepoList
		return m, reloadManifest(m.manifestPath)

	case manifestReloadedMsg:
		if msg.err == nil {
			m.manifest = msg.manifest
			m.errMsg = ""
		} else {
			m.errMsg = msg.err.Error()
		}
		// If the wizard's scheduler.Enable failed, surface it on the destination
		// screen now (after which we clear the latch so it doesn't keep firing).
		if m.scheduleErr != "" {
			m.errMsg = "Could not install cron schedule: " + m.scheduleErr + " (configure manually under Settings)"
			m.scheduleErr = ""
		}
		m.state = m.reloadDest
		return m, nil

	case repoSavedMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			m.state = stateAddRepo
			return m, nil
		}
		m.reloadDest = stateRepoList
		return m, reloadManifest(m.manifestPath)

	case syncCompleteMsg:
		m.syncDone = true
		m.syncResult = msg
		return m, nil
	}

	switch m.state {
	case stateWelcome:
		return m.updateWelcome(msg)
	case statePathSelect:
		return m.updatePathSelect(msg)
	case stateWorking:
		return m, nil
	case stateSuccess:
		return m.updateSuccess(msg)
	case stateScheduleSetup:
		return m.updateScheduleSetup(msg)
	case stateMenu:
		return m.updateMenu(msg)
	case stateRepoList:
		return m.updateRepoList(msg)
	case stateAddRepo:
		return m.updateAddRepo(msg)
	case stateWikiList:
		return m.updateWikiList(msg)
	case stateRSSList:
		return m.updateRSSList(msg)
	case stateHFList:
		return m.updateHFList(msg)
	case stateSync:
		return m.updateSync(msg)
	case stateOSMMap:
		return m.updateOSMMap(msg)
	case stateSettings:
		if key, ok := msg.(tea.KeyMsg); ok && key.String() == "esc" {
			m.state = stateMenu
			return m, nil
		}
		var cmd tea.Cmd
		m.settings, cmd = m.settings.Update(msg)
		return m, cmd
	case stateSearch:
		return m.updateSearch(msg)
	}
	return m, nil
}

func (m model) updateSearch(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "esc":
			m.state = m.searchReturn
			return m, nil
		case "enter":
			r, ok := m.search.Selected()
			if !ok {
				return m, nil
			}
			return m.routeSearchResult(r)
		}
	}
	var cmd tea.Cmd
	m.search, cmd = m.search.Update(msg)
	return m, cmd
}

// routeSearchResult navigates to the source-list state corresponding to the
// search hit. Per-item highlight isn't wired through; we route to the list and
// position the cursor on the matching index where it's straightforward.
func (m model) routeSearchResult(r SearchResult) (tea.Model, tea.Cmd) {
	switch r.Kind {
	case searchKindRepo:
		m.state = stateRepoList
		m.repoListIdx = r.Index
	case searchKindIPFS:
		// IPFS snapshots don't have a dedicated list screen; fall through to
		// the repo list (where they're configured alongside).
		m.state = stateRepoList
	case searchKindWiki:
		m.wikiList = newWikiListModel(m.manifestPath)
		m.wikiList.cursor = r.Index
		m.state = stateWikiList
	case searchKindRSS:
		m.rssList = newRSSListModel(m.manifestPath)
		m.rssList.cursor = r.Index
		m.state = stateRSSList
	case searchKindOSM:
		// OSM regions live in the manifest but the OSM map screen is for
		// adding new regions — route to the menu and surface a hint via the
		// transient menu message.
		m.state = stateMenu
		m.menuMessage = "OSM region: " + r.Name
	case searchKindHF:
		m.hfList = newHFListModel(m.manifestPath)
		m.hfList.width = m.width
		m.hfList.height = m.height
		m.hfList.cursor = r.Index
		m.state = stateHFList
	default:
		m.state = m.searchReturn
	}
	return m, nil
}

func (m model) updateWelcome(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "enter" {
		m.state = statePathSelect
		m.pathInput.Focus()
		return m, textinput.Blink
	}
	return m, nil
}

func (m model) updatePathSelect(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, isKey := msg.(tea.KeyMsg)
	if isKey {
		switch key.String() {
		case "enter":
			path := strings.TrimSpace(m.pathInput.Value())
			if path == "" {
				m.errMsg = "Path cannot be empty."
				return m, nil
			}
			m.state = stateWorking
			m.errMsg = ""
			return m, tea.Batch(validatePath(path), m.spinner.Tick)

		case "up":
			if m.selectedIdx > 0 {
				m.selectedIdx--
				if p := m.suggestions[m.selectedIdx].path; p != "" {
					m.pathInput.SetValue(p)
				}
			}
			return m, nil

		case "down":
			if m.selectedIdx < len(m.suggestions)-1 {
				m.selectedIdx++
				if p := m.suggestions[m.selectedIdx].path; p != "" {
					m.pathInput.SetValue(p)
				}
			}
			return m, nil
		}
	}

	prev := m.pathInput.Value()
	var cmd tea.Cmd
	m.pathInput, cmd = m.pathInput.Update(msg)
	if m.pathInput.Value() != prev {
		m.selectedIdx = len(m.suggestions) - 1
	}
	return m, cmd
}

func (m model) updateSuccess(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "enter" {
		m.scheduleCursor = 0
		m.state = stateScheduleSetup
		return m, nil
	}
	return m, nil
}

func (m model) updateScheduleSetup(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}

	options := []string{"No, I'll sync manually", "Yes, every 6 hours", "Yes, daily"}

	switch key.String() {
	case "up", "k":
		if m.scheduleCursor > 0 {
			m.scheduleCursor--
		}
	case "down", "j":
		if m.scheduleCursor < len(options)-1 {
			m.scheduleCursor++
		}
	case "enter", " ":
		var err error
		switch m.scheduleCursor {
		case 1:
			err = scheduler.Enable("6h")
		case 2:
			err = scheduler.Enable("daily")
		}
		if err != nil {
			// Don't block the wizard — the user can re-enable scheduling
			// later from Settings. Just surface the failure on the menu.
			m.scheduleErr = err.Error()
		}
		m.reloadDest = stateMenu
		return m, reloadManifest(m.manifestPath)
	}

	return m, nil
}

func (m model) updateMenu(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "q":
		return m, tea.Quit
	case "/":
		return m.openSearch(stateMenu)
	case "up", "k", "left", "h":
		if m.menuIdx > 0 {
			m.menuIdx--
		}
	case "down", "j", "right", "l":
		if m.menuIdx < menuItemCount-1 {
			m.menuIdx++
		}
	case "enter", " ":
		return m.activateMenu(m.menuIdx)
	case "r", "1":
		return m.activateMenu(menuItemRepos)
	case "2":
		return m.activateMenu(menuItemHF)
	case "3":
		return m.activateMenu(menuItemMaps)
	case "4":
		return m.activateMenu(menuItemWiki)
	case "5":
		return m.activateMenu(menuItemRSS)
	case "s", "6":
		// 's' opens Settings as a hotkey alias; the sync hotkey ('s' on
		// other screens) lives outside the main menu — pressing 's' here
		// routes to Settings to keep menu hotkeys consistent with the
		// numeric ordering. Sync is reachable via 'S' below.
		return m.activateMenu(menuItemSettings)
	case "S":
		if m.manifestPath != "" {
			m.syncDone = false
			m.state = stateSync
			return m, tea.Batch(startSync(m.manifestPath), m.spinner.Tick)
		}
	case "m":
		m.osmMap = NewOSMMapModel(36.1540, -95.9928, 12).WithDimensions(m.width, m.height)
		m.state = stateOSMMap
		return m, m.osmMap.Init()
	}
	return m, nil
}

// activateMenu performs the navigation associated with a menu index.
// Centralised so 'enter', numeric, and letter hotkeys all dispatch through
// the same code path.
func (m model) activateMenu(idx int) (tea.Model, tea.Cmd) {
	m.menuMessage = ""
	switch idx {
	case menuItemRepos:
		m.state = stateRepoList
	case menuItemHF:
		m.hfList = newHFListModel(m.manifestPath)
		m.hfList.width = m.width
		m.hfList.height = m.height
		m.state = stateHFList
		return m, m.hfList.Init()
	case menuItemWiki:
		m.wikiList = newWikiListModel(m.manifestPath)
		m.state = stateWikiList
	case menuItemRSS:
		m.rssList = newRSSListModel(m.manifestPath)
		m.state = stateRSSList
	case menuItemMaps:
		m.osmMap = NewOSMMapModel(36.1540, -95.9928, 12).WithDimensions(m.width, m.height)
		m.state = stateOSMMap
		return m, m.osmMap.Init()
	case menuItemSettings:
		storageBase := ""
		if m.manifest != nil {
			storageBase = m.manifest.Settings.StorageBase
		}
		m.settings = newSettingsModel(storageBase)
		m.state = stateSettings
		return m, m.settings.Init()
	}
	return m, nil
}

// openSearch enters the global search overlay. returnTo is the state to
// restore when the user presses esc without selecting anything.
func (m model) openSearch(returnTo appState) (tea.Model, tea.Cmd) {
	m.searchReturn = returnTo
	m.search = NewSearchModel(m.manifest)
	m.state = stateSearch
	return m, m.search.Init()
}

func (m model) updateOSMMap(msg tea.Msg) (tea.Model, tea.Cmd) {
	updated, cmd := m.osmMap.Update(msg)
	newMap, ok := updated.(OSMMapModel)
	if !ok {
		return m, cmd
	}
	m.osmMap = newMap
	if newMap.Done {
		// If the user confirmed a region, persist it to the manifest before
		// returning to the menu. Quit signals from the nested model are
		// discarded; the parent program continues running.
		m.state = stateMenu
		if newMap.Selection != nil {
			region := osmRegionFromSelection(newMap)
			if err := addOSMRegion(m.manifestPath, region); err != nil {
				m.errMsg = "Could not save OSM region: " + err.Error()
				return m, nil
			}
			m.menuMessage = fmt.Sprintf("Added OSM region %q", region.Name)
			m.reloadDest = stateMenu
			return m, reloadManifest(m.manifestPath)
		}
		return m, nil
	}
	return m, cmd
}

// osmRegionFromSelection converts the OSM map's confirmed selection into a
// config.OSMRegion. The name is the geocoder's last-jumped target if any,
// otherwise a coordinate-based slug derived from the bbox center.
func osmRegionFromSelection(m OSMMapModel) config.OSMRegion {
	bb := *m.Selection
	name := strings.TrimSpace(m.jumpTarget)
	if name == "" {
		c := bb.Center()
		name = fmt.Sprintf("region_%.3f_%.3f", c.Lat, c.Lng)
	}
	return config.OSMRegion{
		Name:    name,
		Source:  "custom",
		MinLat:  bb.MinLat,
		MinLng:  bb.MinLng,
		MaxLat:  bb.MaxLat,
		MaxLng:  bb.MaxLng,
		Enabled: true,
	}
}

// addOSMRegion appends a region to the manifest. Implemented inline because
// config has no AddOSMRegion helper yet; this is the same load/append/write
// pattern used by config.AddRepo, minus the cross-process lock (the TUI is
// single-process).
func addOSMRegion(manifestPath string, region config.OSMRegion) error {
	mf, err := config.LoadManifest(manifestPath)
	if err != nil {
		return err
	}
	for _, r := range mf.OSMRegions {
		if r.Name == region.Name {
			return fmt.Errorf("region %q already in manifest", region.Name)
		}
	}
	mf.OSMRegions = append(mf.OSMRegions, region)
	return config.WriteManifest(manifestPath, mf)
}

func (m model) updateRepoList(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	repos := 0
	if m.manifest != nil {
		repos = len(m.manifest.Repos)
	}
	switch key.String() {
	case "q":
		return m, tea.Quit
	case "/":
		return m.openSearch(stateRepoList)
	case "esc":
		m.state = stateMenu
	case "a":
		m.errMsg = ""
		m.addFocus = fieldURL
		m.addLFS = false
		m.addEnabled = true
		m.addInputs[fieldURL].SetValue("")
		m.addInputs[fieldBranches].SetValue("")
		m.addInputs[fieldURL].Focus()
		m.addInputs[fieldBranches].Blur()
		m.state = stateAddRepo
		return m, textinput.Blink
	case "e":
		m.state = stateWorking
		return m, openEditor(m.manifestPath)
	case "s":
		if m.manifestPath != "" {
			m.syncDone = false
			m.state = stateSync
			return m, tea.Batch(startSync(m.manifestPath), m.spinner.Tick)
		}
	case "up", "k":
		if m.repoListIdx > 0 {
			m.repoListIdx--
		}
	case "down", "j":
		if m.repoListIdx < repos-1 {
			m.repoListIdx++
		}
	}
	return m, nil
}

func (m model) updateWikiList(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok && m.wikiList.mode == wikiModeList {
		switch key.String() {
		case "q":
			return m, tea.Quit
		case "/":
			return m.openSearch(stateWikiList)
		}
	}

	var cmd tea.Cmd
	m.wikiList, cmd = m.wikiList.Update(msg)

	if m.wikiList.back {
		m.wikiList.back = false
		m.state = stateMenu
		return m, nil
	}

	return m, cmd
}

// updateHFList delegates to hfListModel for the HF Models flow. The host
// model intercepts global hotkeys ('/' for search, 'q' for quit, 's' for
// sync) only while the nested model is in its non-input mode so they don't
// hijack the textinput in the add-flow.
func (m model) updateHFList(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok && m.hfList.mode == hfModeList {
		switch key.String() {
		case "q":
			return m, tea.Quit
		case "/":
			return m.openSearch(stateHFList)
		case "s":
			if m.manifestPath != "" {
				m.syncDone = false
				m.state = stateSync
				return m, tea.Batch(startSync(m.manifestPath), m.spinner.Tick)
			}
		}
	}
	var cmd tea.Cmd
	m.hfList, cmd = m.hfList.Update(msg)
	if m.hfList.back {
		m.hfList.back = false
		m.state = stateMenu
		// Refresh manifest snapshot so the menu count reflects the add.
		if mf, err := config.LoadManifest(m.manifestPath); err == nil {
			m.manifest = mf
		}
		return m, nil
	}
	return m, cmd
}

func (m model) updateRSSList(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "esc":
		m.state = stateMenu
	case "q":
		return m, tea.Quit
	case "/":
		return m.openSearch(stateRSSList)
	case "s":
		if m.manifestPath != "" {
			m.syncDone = false
			m.state = stateSync
			return m, tea.Batch(startSync(m.manifestPath), m.spinner.Tick)
		}
	default:
		var cmd tea.Cmd
		m.rssList, cmd = m.rssList.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m model) updateAddRepo(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		if m.addFocus < fieldLFS {
			var cmd tea.Cmd
			m.addInputs[m.addFocus], cmd = m.addInputs[m.addFocus].Update(msg)
			return m, cmd
		}
		return m, nil
	}

	switch key.String() {
	case "esc":
		m.state = stateRepoList
		m.errMsg = ""
		return m, nil

	case "enter":
		if m.addFocus < fieldLFS {
			m.addInputs[m.addFocus].Blur()
			m.addFocus++
			if m.addFocus < fieldLFS {
				m.addInputs[m.addFocus].Focus()
			}
			return m, textinput.Blink
		}
		return m, m.saveRepo()

	case "tab", "down":
		m.addInputs[m.addFocus].Blur()
		m.addFocus = (m.addFocus + 1) % fieldCount
		if m.addFocus < fieldLFS {
			m.addInputs[m.addFocus].Focus()
		}
		return m, textinput.Blink

	case "shift+tab", "up":
		m.addInputs[m.addFocus].Blur()
		m.addFocus = (m.addFocus - 1 + fieldCount) % fieldCount
		if m.addFocus < fieldLFS {
			m.addInputs[m.addFocus].Focus()
		}
		return m, textinput.Blink

	case " ":
		if m.addFocus == fieldLFS {
			m.addLFS = !m.addLFS
		}
		return m, nil
	}

	if m.addFocus < fieldLFS {
		var cmd tea.Cmd
		m.addInputs[m.addFocus], cmd = m.addInputs[m.addFocus].Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m model) updateSync(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	if !m.syncDone {
		return m, nil
	}
	switch key.String() {
	case "esc", "enter":
		m.state = stateMenu
	case "q":
		return m, tea.Quit
	}
	return m, nil
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

func (m model) View() string {
	switch m.state {
	case stateWelcome:
		return m.viewWelcome()
	case statePathSelect:
		return m.viewPathSelect()
	case stateWorking:
		return m.viewWorking()
	case stateSuccess:
		return m.viewSuccess()
	case stateMenu:
		return m.viewMenu()
	case stateRepoList:
		return m.viewRepoList()
	case stateAddRepo:
		return m.viewAddRepo()
	case stateWikiList:
		return m.layout(m.wikiList.View(), m.wikiList.hints()...)
	case stateRSSList:
		return m.layout(m.rssList.View(), "s sync", "esc back", "q quit")
	case stateHFList:
		return m.layout(m.hfList.View(), m.hfList.hints()...)
	case stateSync:
		return m.viewSync()
	case stateOSMMap:
		return m.osmMap.View()
	case stateScheduleSetup:
		return m.viewScheduleSetup()
	case stateSettings:
		return m.layout(m.settings.View(), "enter apply", "esc back", "q quit")
	case stateSearch:
		return m.viewSearch()
	}
	return ""
}

// viewSearch renders the global search overlay centred over the current frame.
func (m model) viewSearch() string {
	body := m.search.View(m.contentW())
	frame := m.frame(body)
	return lipgloss.JoinVertical(lipgloss.Left,
		frame,
		hintBar("↑↓ navigate", "enter open", "esc cancel"),
	)
}

// layout composes a full-screen frame with a hint bar below it.
func (m model) layout(content string, hints ...string) string {
	return lipgloss.JoinVertical(lipgloss.Left,
		m.frame(content),
		hintBar(hints...),
	)
}

// --- Welcome ---

func (m model) viewWelcome() string {
	rat := styleAccent.Render("  (\\  /)\n  ( >.< )\n  (\")_(\")  ")
	title := styleTitle.Render("P A C K R A T")
	tagline := styleSubtitle.Render("Git & IPFS Archival")

	header := lipgloss.JoinHorizontal(lipgloss.Center, rat, "  ", lipgloss.JoinVertical(lipgloss.Left, title, tagline))

	body := strings.Join([]string{
		header,
		"",
		divider(m.contentW()),
		"",
		styleDim.Render("Keeps local mirrors of repositories and IPFS"),
		styleDim.Render("snapshots — so you own a copy when you need it."),
		"",
		styleDim.Render("First-run wizard will:"),
		"",
		styleStepNum.Render("  ①") + styleDim.Render("  Choose a storage location"),
		styleStepNum.Render("  ②") + styleDim.Render("  Create directory structure"),
		styleStepNum.Render("  ③") + styleDim.Render("  Write ~/.packrat/packrat.toml"),
		"",
	}, "\n")

	return m.layout(body, "enter ↵  begin", "ctrl+c  exit")
}

// --- Path Select ---

func (m model) viewPathSelect() string {
	lines := []string{
		styleTitle.Render("✦ Choose Archive Location"),
		"",
		divider(m.contentW()),
		"",
	}

	for i, s := range m.suggestions {
		if i == m.selectedIdx {
			lines = append(lines, styleSelected.Render("  ▸ "+s.label))
		} else {
			lines = append(lines, styleDim.Render("    "+s.label))
		}
	}

	path := m.pathInput.Value()
	preview := ""
	if path != "" {
		preview = strings.Join([]string{
			"",
			styleFieldLabel.Render("  Will create"),
			styleTree.Render("    " + path + "/"),
			styleTree.Render("    ├── mirrors/"),
			styleTree.Render("    └── snapshots/"),
		}, "\n")
	}

	lines = append(lines,
		"",
		styleFieldLabel.Render("  Path"),
		"  "+m.pathInput.View(),
		preview,
	)

	if m.errMsg != "" {
		lines = append(lines, "", styleError.Render("  ✗ "+m.errMsg))
	}

	return m.layout(strings.Join(lines, "\n"), "↑↓ select", "enter confirm", "ctrl+c exit")
}

// --- Working ---

func (m model) viewWorking() string {
	body := strings.Join([]string{
		styleTitle.Render("✦ Setting Up"),
		"",
		divider(m.contentW()),
		"",
		m.spinner.View() + "  " + styleDim.Render("Working…"),
		"",
	}, "\n")
	return m.frame(body)
}

// --- Success ---

func (m model) viewSuccess() string {
	body := strings.Join([]string{
		styleSuccess.Render("✓ Ready to Archive"),
		"",
		divider(m.contentW()),
		"",
		styleFieldLabel.Render("  Storage") + "   " + styleAccent.Render(m.storagePath),
		styleTree.Render("             ├── mirrors/"),
		styleTree.Render("             └── snapshots/"),
		"",
		styleFieldLabel.Render("  Config") + "    " + styleAccent.Render(m.manifestPath),
		"",
	}, "\n")
	return m.layout(body, "enter ↵  continue")
}

// --- Schedule Setup (wizard step) ---

func (m model) viewScheduleSetup() string {
	options := []string{
		"No, I'll sync manually",
		"Yes, every 6 hours",
		"Yes, daily",
	}

	lines := []string{
		styleTitle.Render("✦ Automatic Sync"),
		"",
		divider(m.contentW()),
		"",
		styleDim.Render("Enable automatic background syncing?"),
		"",
	}

	for i, opt := range options {
		cursor := "  "
		if i == m.scheduleCursor {
			cursor = styleAccent.Render(" ▸")
		}
		indicator := "○"
		if i == m.scheduleCursor {
			indicator = styleAccent.Render("◉")
		}
		lines = append(lines, fmt.Sprintf("%s %s %s", cursor, indicator, opt))
	}

	lines = append(lines, "", styleDim.Render("  (You can change this later in Settings)"))

	return m.layout(strings.Join(lines, "\n"), "↑↓ select", "enter confirm")
}

// --- Main Menu ---

// menuCardW / menuCardH are the per-card dimensions (lipgloss content size,
// excluding border). 24×7 fits a chunky emoji, label, and "{n} {noun}" line
// with breathing whitespace top + bottom.
const (
	menuCardW = 24
	menuCardH = 7
)

func (m model) viewMenu() string {
	totalRepos, _ := m.menuCounts()

	type menuItem struct {
		emoji    string
		label    string
		subtitle string
	}
	sourceItems := []menuItem{
		{emojiRepos, "Repositories", cardSubtitle(totalRepos, "mirrored")},
		{emojiHF, "HF Models", cardSubtitle(m.countModels(), "models")},
		{emojiMaps, "Maps", cardSubtitle(m.countRegions(), "regions")},
		{emojiWiki, "Wiki Pages", cardSubtitle(m.countArticles(), "articles")},
		{emojiRSS, "RSS Feeds", cardSubtitle(m.countFeeds(), "feeds")},
	}

	cw := m.contentW()

	// Render each source as a card.
	cards := make([]string, len(sourceItems))
	for i, item := range sourceItems {
		cards[i] = renderMenuCard(item.emoji, item.label, item.subtitle, i == m.menuIdx)
	}

	grid := layoutMenuGrid(cards, cw)

	// Settings card spans the grid width (or the available content width,
	// whichever is smaller) and uses a lower-profile padding.
	settingsCard := renderSettingsCard(cw, m.menuIdx == menuItemSettings)

	rule := styleDim.Render(strings.Repeat("─", cw))

	parts := []string{
		styleTitle.Render("✦ " + emojiPackrat + " PACKRAT"),
		"",
		grid,
		"",
		rule,
		"",
		settingsCard,
	}

	if m.menuMessage != "" {
		parts = append(parts, "", styleSuccess.Render("  ✓ "+m.menuMessage))
	}
	if m.errMsg != "" {
		parts = append(parts, "", styleError.Render("  ✗ "+m.errMsg))
	}

	body := strings.Join(parts, "\n")
	return m.layout(body, "↑↓←→ navigate", "enter open", "/ search", "S sync", "q quit")
}

// cardSubtitle formats "{n} {noun}" for a card's secondary line.
func cardSubtitle(n int, noun string) string {
	return fmt.Sprintf("%d %s", n, noun)
}

// renderMenuCard renders one source card with emoji, label, and subtitle.
// Width and height are fixed (menuCardW × menuCardH) so cards in a row align.
func renderMenuCard(emoji, label, subtitle string, selected bool) string {
	labelStyle := menuCardLabelNormal
	if selected {
		labelStyle = menuCardLabelSelected
	}
	body := lipgloss.JoinVertical(
		lipgloss.Left,
		"",
		menuCardEmoji.Render(emoji),
		"",
		labelStyle.Render(truncRunes(label, menuCardW-2)),
		menuCardSubtitle.Render(truncRunes(subtitle, menuCardW-2)),
	)
	return menuCardStyle(selected, menuCardW, menuCardH).Render(body)
}

// renderSettingsCard renders the lower-profile settings card spanning the
// available content width. emoji + label sit inline.
func renderSettingsCard(cw int, selected bool) string {
	// The card's outer width (border included) shouldn't exceed cw. lipgloss
	// Width sets content width, with a 2-cell border overhead — subtract it.
	w := cw - 2
	if w < menuCardW {
		w = menuCardW
	}
	labelStyle := menuCardLabelNormal
	if selected {
		labelStyle = menuCardLabelSelected
	}
	body := menuCardEmoji.Render(emojiSettings) + "  " + labelStyle.Render("Settings")
	border := menuCardBorderDim
	if selected {
		border = menuCardBorderSelected
	}
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		Padding(0, 2).
		Width(w).
		Render(body)
}

// layoutMenuGrid arranges the source cards into a responsive grid. Breakpoints
// are computed from each card's outer width (content width + 2-cell border).
// A 1-cell horizontal gap is reserved between cards in a row.
func layoutMenuGrid(cards []string, cw int) string {
	const gap = 2 // horizontal gap between cards (cells)
	cardOuter := menuCardW + 2

	fitsRow := func(n int) bool {
		// n cards + (n-1) gap cells must fit in cw.
		return cw >= n*cardOuter+(n-1)*gap
	}

	gapStr := strings.Repeat(" ", gap)
	joinRow := func(row []string) string {
		out := make([]string, 0, 2*len(row)-1)
		for i, c := range row {
			if i > 0 {
				out = append(out, gapStr)
			}
			out = append(out, c)
		}
		return lipgloss.JoinHorizontal(lipgloss.Top, out...)
	}

	var rows []string
	switch {
	case fitsRow(5):
		rows = []string{joinRow(cards)}
	case fitsRow(3):
		rows = []string{joinRow(cards[:3]), joinRow(cards[3:])}
	case fitsRow(2):
		rows = []string{
			joinRow(cards[:2]),
			joinRow(cards[2:4]),
			joinRow(cards[4:]),
		}
	default:
		rows = make([]string, len(cards))
		copy(rows, cards)
	}

	// Insert a blank row between grid rows for breathing room.
	out := make([]string, 0, 2*len(rows)-1)
	for i, r := range rows {
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, r)
	}
	return lipgloss.JoinVertical(lipgloss.Left, out...)
}

// menuCounts checks the filesystem to count synced repos.
func (m model) menuCounts() (totalRepos, syncedRepos int) {
	if m.manifest == nil || m.manifest.Settings.StorageBase == "" {
		return
	}
	base := m.manifest.Settings.StorageBase
	totalRepos = len(m.manifest.Repos)
	for _, r := range m.manifest.Repos {
		if !r.Enabled {
			continue
		}
		p, err := storage.MirrorPath(base, r.URL)
		if err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(p, "HEAD")); err == nil {
			syncedRepos++
		}
	}
	return
}

func (m model) countArticles() int {
	if m.manifest == nil {
		return 0
	}
	return len(m.manifest.WikiPages)
}

func (m model) countFeeds() int {
	if m.manifest == nil {
		return 0
	}
	return len(m.manifest.Feeds)
}

func (m model) countRegions() int {
	if m.manifest == nil {
		return 0
	}
	return len(m.manifest.OSMRegions)
}

func (m model) countModels() int {
	if m.manifest == nil {
		return 0
	}
	return len(m.manifest.HFModels)
}

// --- Repo List ---

func (m model) viewRepoList() string {
	lines := []string{
		styleTitle.Render("✦ Repositories"),
		"",
		divider(m.contentW()),
		"",
	}

	if m.manifest == nil || len(m.manifest.Repos) == 0 {
		lines = append(lines,
			styleDim.Render("  No repositories configured yet."),
			"",
			styleDim.Render("  Press ") + styleAccent.Render("a") + styleDim.Render(" to add one via the TUI,"),
			styleDim.Render("  or ") + styleAccent.Render("e") + styleDim.Render(" to edit the config file directly."),
			"",
		)
	} else {
		for i, r := range m.manifest.Repos {
			name := repoDisplayName(r.URL)
			cursor := "  "
			nameStyle := styleNormal
			statusStyle := styleEnabled
			status := "enabled"
			if !r.Enabled {
				statusStyle = styleDisabled
				status = "disabled"
				nameStyle = styleDim
			}
			if i == m.repoListIdx {
				cursor = styleAccent.Render("▸ ")
				nameStyle = styleSelected
			}
			renderedName := nameStyle.Render(name)
			renderedStatus := statusStyle.Render(status)
			padding := m.contentW() - lipgloss.Width(cursor) - lipgloss.Width(renderedName) - lipgloss.Width(renderedStatus) - 2
			if padding < 1 {
				padding = 1
			}
			lines = append(lines,
				cursor+renderedName+strings.Repeat(" ", padding)+renderedStatus,
			)
		}
		lines = append(lines, "")
	}

	if m.errMsg != "" {
		lines = append(lines, styleError.Render("  ✗ "+m.errMsg), "")
	}

	return m.layout(strings.Join(lines, "\n"), "a add", "e edit toml", "s sync", "esc back", "q quit")
}

// --- Add Repo Form ---

func (m model) viewAddRepo() string {
	focusStyle := func(field int) lipgloss.Style {
		if m.addFocus == field {
			return styleAccent
		}
		return styleFieldLabel
	}

	lfsCheck := "[ ]"
	if m.addLFS {
		lfsCheck = styleSuccess.Render("[✓]")
	}

	lines := []string{
		styleTitle.Render("✦ Add Repository"),
		"",
		divider(m.contentW()),
		"",
		focusStyle(fieldURL).Render("  URL"),
		"  " + m.addInputs[fieldURL].View(),
		"",
		focusStyle(fieldBranches).Render("  Branches") + styleDim.Render("  (blank = all)"),
		"  " + m.addInputs[fieldBranches].View(),
		"",
		focusStyle(fieldLFS).Render("  LFS") + "   " + lfsCheck + styleDim.Render("  fetch LFS objects"),
		"",
	}

	if m.errMsg != "" {
		lines = append(lines, styleError.Render("  ✗ "+m.errMsg), "")
	}

	return m.layout(strings.Join(lines, "\n"), "tab next field", "space toggle LFS", "enter save", "esc cancel")
}

// --- Sync View ---

func (m model) viewSync() string {
	if !m.syncDone {
		body := strings.Join([]string{
			styleTitle.Render("✦ Syncing"),
			"",
			divider(m.contentW()),
			"",
			m.spinner.View() + "  " + styleDim.Render("Syncing repositories and snapshots…"),
			"",
		}, "\n")
		return m.frame(body)
	}

	cw := m.contentW()
	lines := []string{
		styleTitle.Render("✦ Sync Results"),
		"",
		divider(cw),
		"",
	}

	// Each source projects its results into []syncRow, then defers to the
	// generic renderSyncSection — replacing 4 copy-pasted ~50-line blocks.
	lines = append(lines, renderSyncSection("Repositories", emojiRepos,
		gitRows(m.syncResult.gitSummary), m.syncResult.gitErr, cw,
		"No repos in manifest.", gitFooter(m.syncResult.gitSummary))...)
	lines = append(lines, "")

	lines = append(lines, renderSyncSection("IPFS Snapshots", emojiIPFS,
		ipfsRows(m.syncResult.ipfsResults), m.syncResult.ipfsErr, cw,
		"No snapshots in manifest.", ipfsFooter(m.syncResult.ipfsResults))...)
	lines = append(lines, "")

	lines = append(lines, renderSyncSection("Wiki Pages", emojiWiki,
		wikiRows(m.syncResult.wikiResults), m.syncResult.wikiErr, cw,
		"No pages in manifest.", wikiFooter(m.syncResult.wikiResults))...)
	lines = append(lines, "")

	lines = append(lines, renderSyncSection("RSS Feeds", emojiRSS,
		rssRows(m.syncResult.rssResults), m.syncResult.rssErr, cw,
		"No feeds in manifest.", rssFooter(m.syncResult.rssResults))...)
	lines = append(lines, "")

	lines = append(lines, renderSyncSection("Maps", emojiMaps,
		osmRows(m.syncResult.osmResults), m.syncResult.osmErr, cw,
		"No maps configured.", osmFooter(m.syncResult.osmResults))...)
	lines = append(lines, "")

	lines = append(lines, renderSyncSection("HF Models", emojiHF,
		hfRows(m.syncResult.hfResults), m.syncResult.hfErr, cw,
		"No HF models configured.", hfFooter(m.syncResult.hfResults))...)
	lines = append(lines, "")

	return m.layout(strings.Join(lines, "\n"), "enter/esc back", "q quit")
}

// ---------------------------------------------------------------------------
// Async Cmds
// ---------------------------------------------------------------------------

func validatePath(rawPath string) tea.Cmd {
	return func() tea.Msg {
		resolved, err := expandPath(rawPath)
		if err != nil {
			return validatedMsg{err: err}
		}
		if err := os.MkdirAll(resolved, 0o755); err != nil {
			return validatedMsg{err: fmt.Errorf("cannot create directory: %w", err)}
		}
		probe := filepath.Join(resolved, ".packrat-write-probe")
		if err := os.WriteFile(probe, []byte(""), 0o644); err != nil {
			return validatedMsg{err: fmt.Errorf("directory is not writable: %w", err)}
		}
		os.Remove(probe)
		return validatedMsg{resolvedPath: resolved}
	}
}

func finalizeSetup(storagePath string) tea.Cmd {
	return func() tea.Msg {
		for _, sub := range []string{"mirrors", "snapshots"} {
			if err := os.MkdirAll(filepath.Join(storagePath, sub), 0o755); err != nil {
				return finalizedMsg{err: fmt.Errorf("cannot create %s/: %w", sub, err)}
			}
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return finalizedMsg{err: err}
		}
		configDir := filepath.Join(home, ".packrat")
		if err := os.MkdirAll(configDir, 0o755); err != nil {
			return finalizedMsg{err: fmt.Errorf("cannot create ~/.packrat/: %w", err)}
		}
		manifestPath := filepath.Join(configDir, "packrat.toml")
		manifest := &config.Manifest{
			Settings: config.Settings{StorageBase: storagePath},
		}
		if err := config.WriteManifest(manifestPath, manifest); err != nil {
			return finalizedMsg{err: fmt.Errorf("cannot write manifest: %w", err)}
		}
		return finalizedMsg{manifestPath: manifestPath}
	}
}

func reloadManifest(manifestPath string) tea.Cmd {
	return func() tea.Msg {
		m, err := config.LoadManifest(manifestPath)
		return manifestReloadedMsg{manifest: m, err: err}
	}
}

func openEditor(manifestPath string) tea.Cmd {
	editor := strings.TrimSpace(os.Getenv("EDITOR"))
	if editor == "" {
		editor = "vi"
	}
	// Honour the standard EDITOR convention which permits arguments
	// (e.g. "vim -u NONE", "code -w"). strings.Fields is the conventional
	// split — quoted arguments are not handled, but neither does git or vipe.
	parts := strings.Fields(editor)
	args := append(parts[1:], manifestPath)
	c := exec.Command(parts[0], args...)
	return tea.ExecProcess(c, func(err error) tea.Msg {
		return editorFinishedMsg{err: err}
	})
}

func (m model) saveRepo() tea.Cmd {
	url := strings.TrimSpace(m.addInputs[fieldURL].Value())
	if url == "" {
		return func() tea.Msg {
			return repoSavedMsg{err: fmt.Errorf("URL cannot be empty")}
		}
	}
	var branches []string
	if raw := strings.TrimSpace(m.addInputs[fieldBranches].Value()); raw != "" {
		for _, b := range strings.Split(raw, ",") {
			if b = strings.TrimSpace(b); b != "" {
				branches = append(branches, b)
			}
		}
	}
	repo := config.Repo{
		URL:      url,
		Branches: branches,
		LFS:      m.addLFS,
		Enabled:  m.addEnabled,
	}
	manifestPath := m.manifestPath
	return func() tea.Msg {
		err := config.AddRepo(manifestPath, repo)
		return repoSavedMsg{err: err}
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func expandPath(p string) (string, error) {
	if p == "~" {
		return os.UserHomeDir()
	}
	if strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, p[2:]), nil
	}
	return filepath.Abs(p)
}

func repoDisplayName(url string) string {
	url = strings.TrimSuffix(url, ".git")
	url = strings.TrimPrefix(url, "https://")
	url = strings.TrimPrefix(url, "http://")
	url = strings.TrimPrefix(url, "git@")
	url = strings.ReplaceAll(url, ":", "/")
	return url
}

// truncRunes returns s truncated to at most n runes, with "…" appended if
// truncation occurred. Operates on runes, not bytes — safe for multi-byte
// UTF-8 input (so "café" never gets cut mid-rune into invalid bytes).
func truncRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n == 1 {
		return "…"
	}
	return string(r[:n-1]) + "…"
}

// truncRunesMid abbreviates s to ~n runes by collapsing the middle.
// Useful for long URLs where head and tail carry meaning (host + path tail).
func truncRunesMid(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n < 4 {
		return truncRunes(s, n)
	}
	half := (n - 1) / 2
	return string(r[:half]) + "…" + string(r[len(r)-(n-1-half):])
}

// ---------------------------------------------------------------------------
// Entry point
// ---------------------------------------------------------------------------

// Run starts the TUI. If ~/.packrat/packrat.toml does not exist the
// first-run wizard is shown first.
func Run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("cannot determine home directory: %w", err)
	}

	manifestPath := filepath.Join(home, ".packrat", "packrat.toml")
	_, statErr := os.Stat(manifestPath)
	runWizard := os.IsNotExist(statErr)

	m := initialModel(runWizard)
	if !runWizard {
		m.manifestPath = manifestPath
		if mf, loadErr := config.LoadManifest(manifestPath); loadErr == nil {
			m.manifest = mf
		}
	}

	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err = p.Run()
	return err
}
