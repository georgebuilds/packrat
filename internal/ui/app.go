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
	stateSync                   // sync in-progress / results
	stateOSMMap                 // interactive OSM region selector
	stateSettings               // settings screen
)

// add-repo form field indexes
const (
	fieldURL      = 0
	fieldBranches = 1
	fieldLFS      = 2
	fieldCount    = 3
)

// main menu item indexes
const (
	menuItemRepos    = 0
	menuItemWiki     = 1
	menuItemRSS      = 2
	menuItemOSM      = 3
	menuItemSettings = 4
	menuItemCount    = 5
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

	// sync
	syncDone   bool
	syncResult syncCompleteMsg

	// OSM map selector
	osmMap OSMMapModel

	// settings
	settings       settingsModel
	scheduleCursor int    // wizard scheduling step cursor
	scheduleErr    string // surfaces a scheduler.Enable failure on the success screen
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
	case "up", "k":
		if m.menuIdx > 0 {
			m.menuIdx--
		}
	case "down", "j":
		if m.menuIdx < menuItemCount-1 {
			m.menuIdx++
		}
	case "enter", " ":
		m.menuMessage = ""
		switch m.menuIdx {
		case menuItemRepos:
			m.state = stateRepoList
		case menuItemWiki:
			m.wikiList = newWikiListModel(m.manifestPath)
			m.state = stateWikiList
		case menuItemRSS:
			m.rssList = newRSSListModel(m.manifestPath)
			m.state = stateRSSList
		case menuItemOSM:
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
	case "r", "1":
		m.menuMessage = ""
		m.state = stateRepoList
	case "2":
		m.menuMessage = ""
		m.wikiList = newWikiListModel(m.manifestPath)
		m.state = stateWikiList
	case "3":
		m.menuMessage = ""
		m.rssList = newRSSListModel(m.manifestPath)
		m.state = stateRSSList
	case "4":
		m.menuMessage = ""
		m.osmMap = NewOSMMapModel(36.1540, -95.9928, 12).WithDimensions(m.width, m.height)
		m.state = stateOSMMap
		return m, m.osmMap.Init()
	case "5":
		m.menuMessage = ""
		storageBase := ""
		if m.manifest != nil {
			storageBase = m.manifest.Settings.StorageBase
		}
		m.settings = newSettingsModel(storageBase)
		m.state = stateSettings
		return m, m.settings.Init()
	case "s":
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
	// 'q' quits the app from the top-level list; let the wiki model handle
	// it in sub-modes (search, results, article).
	if key, ok := msg.(tea.KeyMsg); ok && key.String() == "q" && m.wikiList.mode == wikiModeList {
		return m, tea.Quit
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
	case stateSync:
		return m.viewSync()
	case stateOSMMap:
		return m.osmMap.View()
	case stateScheduleSetup:
		return m.viewScheduleSetup()
	case stateSettings:
		return m.layout(m.settings.View(), "enter apply", "esc back", "q quit")
	}
	return ""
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

func (m model) viewMenu() string {
	totalRepos, syncedRepos := m.menuCounts()

	type menuItem struct {
		label  string
		detail string
	}
	items := []menuItem{
		{"Repositories", fmt.Sprintf("%d repos, %d synced", totalRepos, syncedRepos)},
		{"Wikipedia Pages", m.countWiki()},
		{"RSS Feeds", m.countRSS()},
		{"OSM Regions", m.countOSM()},
		{"Settings", ""},
	}

	lines := []string{
		styleTitle.Render("✦ PACKRAT"),
		"",
		divider(m.contentW()),
		"",
	}

	for i, item := range items {
		labelStyled := styleSelected.Render(item.label)
		if i != m.menuIdx {
			labelStyled = styleNormal.Render(item.label)
		}
		detailStyled := styleAccent.Render(item.detail)
		if i != m.menuIdx {
			detailStyled = styleDim.Render(item.detail)
		}
		pad := m.contentW() - lipgloss.Width(labelStyled) - lipgloss.Width(detailStyled) - 5
		if pad < 1 {
			pad = 1
		}
		if i == m.menuIdx {
			line := styleAccent.Render(" ▸ ") + labelStyled + strings.Repeat(" ", pad) + detailStyled
			lines = append(lines, line)
		} else {
			line := "   " + labelStyled + strings.Repeat(" ", pad) + detailStyled
			lines = append(lines, line)
		}
	}

	if m.menuMessage != "" {
		lines = append(lines, "", styleSuccess.Render("  ✓ "+m.menuMessage))
	}
	if m.errMsg != "" {
		lines = append(lines, "", styleError.Render("  ✗ "+m.errMsg))
	}

	return m.layout(strings.Join(lines, "\n"), "enter open", "s sync all", "m map", "↑↓ navigate", "q quit")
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

func (m model) countWiki() string {
	if m.manifest == nil {
		return "0 pages, 0 enabled"
	}
	total := len(m.manifest.WikiPages)
	enabled := 0
	for _, p := range m.manifest.WikiPages {
		if p.Enabled {
			enabled++
		}
	}
	return fmt.Sprintf("%d pages, %d enabled", total, enabled)
}

func (m model) countRSS() string {
	if m.manifest == nil {
		return "0 feeds, 0 enabled"
	}
	total := len(m.manifest.Feeds)
	enabled := 0
	for _, f := range m.manifest.Feeds {
		if f.Enabled {
			enabled++
		}
	}
	return fmt.Sprintf("%d feeds, %d enabled", total, enabled)
}

func (m model) countOSM() string {
	if m.manifest == nil {
		return "0 regions, 0 enabled"
	}
	total := len(m.manifest.OSMRegions)
	enabled := 0
	for _, r := range m.manifest.OSMRegions {
		if r.Enabled {
			enabled++
		}
	}
	return fmt.Sprintf("%d regions, %d enabled", total, enabled)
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

	lines := []string{
		styleTitle.Render("✦ Sync Results"),
		"",
		divider(m.contentW()),
		"",
	}

	// Git section
	if m.syncResult.gitErr != nil {
		lines = append(lines,
			styleFieldLabel.Render("  Git Repositories"),
			styleError.Render("  ✗ "+m.syncResult.gitErr.Error()),
			"",
		)
	} else if m.syncResult.gitSummary != nil && m.syncResult.gitSummary.TotalProcessed() > 0 {
		lines = append(lines, styleFieldLabel.Render("  Git Repositories"))
		nameW := m.contentW()/2 - 4
		if nameW < 15 {
			nameW = 15
		}
		for _, r := range m.syncResult.gitSummary.Results {
			name := truncRunes(repoDisplayName(r.RepoURL), nameW)
			renderedName := styleNormal.Render(name)
			pad := nameW - lipgloss.Width(renderedName) + 2
			if pad < 1 {
				pad = 1
			}
			var icon, detail string
			switch {
			case r.Error != nil:
				icon = styleError.Render("  ✗ ")
				detail = styleError.Render(r.Error.Error())
			case r.Action == "cloned":
				icon = styleSuccess.Render("  ✓ ")
				detail = styleDim.Render(fmt.Sprintf("cloned   %v", r.Duration.Round(1e6)))
			case r.Action == "fetched":
				icon = styleSuccess.Render("  ✓ ")
				detail = styleDim.Render(fmt.Sprintf("fetched  %v", r.Duration.Round(1e6)))
			default:
				icon = styleDim.Render("  - ")
				detail = styleDim.Render("skipped")
			}
			lines = append(lines, icon+renderedName+strings.Repeat(" ", pad)+detail)
			if tail := tailLines(r.Output, maxOutputLines); tail != "" {
				for _, ln := range strings.Split(tail, "\n") {
					lines = append(lines, styleDim.Render("      "+ln))
				}
			}
		}
		s := m.syncResult.gitSummary
		lines = append(lines,
			"",
			styleDim.Render(fmt.Sprintf("  %d cloned, %d fetched, %d skipped, %d errors",
				len(s.Cloned()), len(s.Fetched()), len(s.Skipped()), len(s.Failed()))),
		)
	} else if m.syncResult.gitSummary != nil {
		lines = append(lines,
			styleFieldLabel.Render("  Git Repositories"),
			styleDim.Render("  No repos in manifest."),
		)
	}

	// IPFS section
	lines = append(lines, "")
	if m.syncResult.ipfsErr != nil {
		lines = append(lines,
			styleFieldLabel.Render("  IPFS Snapshots"),
			styleError.Render("  ✗ "+m.syncResult.ipfsErr.Error()),
		)
	} else if len(m.syncResult.ipfsResults) > 0 {
		lines = append(lines, styleFieldLabel.Render("  IPFS Snapshots"))
		nameW := m.contentW()/2 - 4
		if nameW < 15 {
			nameW = 15
		}
		var dlCount, skipCount, errCount int
		for _, r := range m.syncResult.ipfsResults {
			label := r.Name
			if label == "" {
				label = truncRunesMid(r.SnapshotURL, nameW)
			} else {
				label = truncRunes(label, nameW)
			}
			renderedLabel := styleNormal.Render(label)
			pad := nameW - lipgloss.Width(renderedLabel) + 2
			if pad < 1 {
				pad = 1
			}
			var icon, detail string
			switch {
			case r.Error != nil:
				icon = styleError.Render("  ✗ ")
				detail = styleError.Render(r.Error.Error())
				errCount++
			case r.Action == "downloaded":
				icon = styleSuccess.Render("  ✓ ")
				detail = styleDim.Render(fmt.Sprintf("%s  %v", formatBytes(r.Size), r.Duration.Round(1e6)))
				dlCount++
			default:
				icon = styleDim.Render("  - ")
				detail = styleDim.Render("cached")
				skipCount++
			}
			lines = append(lines, icon+renderedLabel+strings.Repeat(" ", pad)+detail)
		}
		lines = append(lines,
			"",
			styleDim.Render(fmt.Sprintf("  %d downloaded, %d cached, %d errors", dlCount, skipCount, errCount)),
		)
	} else {
		lines = append(lines,
			styleFieldLabel.Render("  IPFS Snapshots"),
			styleDim.Render("  No snapshots in manifest."),
		)
	}

	// Wikipedia section
	lines = append(lines, "")
	if m.syncResult.wikiErr != nil {
		lines = append(lines,
			styleFieldLabel.Render("  Wikipedia Pages"),
			styleError.Render("  ✗ "+m.syncResult.wikiErr.Error()),
		)
	} else if len(m.syncResult.wikiResults) > 0 {
		lines = append(lines, styleFieldLabel.Render("  Wikipedia Pages"))
		nameW := m.contentW()/2 - 4
		if nameW < 15 {
			nameW = 15
		}
		var archivedCount, unchangedCount, skipCount, errCount int
		for _, r := range m.syncResult.wikiResults {
			label := r.Name
			if label == "" {
				label = r.PageURL
			}
			label = truncRunes(label, nameW)
			renderedLabel := styleNormal.Render(label)
			pad := nameW - lipgloss.Width(renderedLabel) + 2
			if pad < 1 {
				pad = 1
			}
			var icon, detail string
			switch {
			case r.Error != nil:
				icon = styleError.Render("  ✗ ")
				detail = styleError.Render(r.Error.Error())
				errCount++
			case r.Action == "archived":
				icon = styleSuccess.Render("  ✓ ")
				detail = styleDim.Render(fmt.Sprintf("%s  %v", formatBytes(r.Size), r.Duration.Round(1e6)))
				archivedCount++
			case r.Action == "unchanged":
				icon = styleDim.Render("  - ")
				detail = styleDim.Render("unchanged")
				unchangedCount++
			default:
				icon = styleDim.Render("  - ")
				detail = styleDim.Render("skipped")
				skipCount++
			}
			lines = append(lines, icon+renderedLabel+strings.Repeat(" ", pad)+detail)
		}
		lines = append(lines,
			"",
			styleDim.Render(fmt.Sprintf("  %d archived, %d unchanged, %d skipped, %d errors",
				archivedCount, unchangedCount, skipCount, errCount)),
		)
	} else {
		lines = append(lines,
			styleFieldLabel.Render("  Wikipedia Pages"),
			styleDim.Render("  No pages in manifest."),
		)
	}

	// RSS section
	lines = append(lines, "")
	if m.syncResult.rssErr != nil {
		lines = append(lines,
			styleFieldLabel.Render("  RSS Feeds"),
			styleError.Render("  ✗ "+m.syncResult.rssErr.Error()),
		)
	} else if len(m.syncResult.rssResults) > 0 {
		lines = append(lines, styleFieldLabel.Render("  RSS Feeds"))
		nameW := m.contentW()/2 - 4
		if nameW < 15 {
			nameW = 15
		}
		var syncedCount, unchangedCount, skipCount, errCount int
		for _, r := range m.syncResult.rssResults {
			label := r.Name
			if label == "" {
				label = r.FeedURL
			}
			label = truncRunes(label, nameW)
			renderedLabel := styleNormal.Render(label)
			pad := nameW - lipgloss.Width(renderedLabel) + 2
			if pad < 1 {
				pad = 1
			}
			var icon, detail string
			switch {
			case r.Error != nil:
				icon = styleError.Render("  ✗ ")
				detail = styleError.Render(r.Error.Error())
				errCount++
			case r.Action == "synced":
				icon = styleSuccess.Render("  ✓ ")
				detail = styleDim.Render(fmt.Sprintf("+%d items  %v", r.NewItems, r.Duration.Round(1e6)))
				syncedCount++
			case r.Action == "unchanged":
				icon = styleDim.Render("  - ")
				detail = styleDim.Render("unchanged")
				unchangedCount++
			default:
				icon = styleDim.Render("  - ")
				detail = styleDim.Render("skipped")
				skipCount++
			}
			lines = append(lines, icon+renderedLabel+strings.Repeat(" ", pad)+detail)
		}
		lines = append(lines,
			"",
			styleDim.Render(fmt.Sprintf("  %d synced, %d unchanged, %d skipped, %d errors",
				syncedCount, unchangedCount, skipCount, errCount)),
		)
	} else {
		lines = append(lines,
			styleFieldLabel.Render("  RSS Feeds"),
			styleDim.Render("  No feeds in manifest."),
		)
	}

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
