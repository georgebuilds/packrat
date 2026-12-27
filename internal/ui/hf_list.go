package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/hf"
)

// hfMode is the internal step within the HF Models flow. The list mode is
// the landing screen; the input/estimating/confirm/error modes form the
// linear add-a-model wizard.
type hfMode int

const (
	hfModeList       hfMode = iota
	hfModeAddInput          // step 1: owner/name textinput
	hfModeEstimating        // step 2: async Tree() in flight, spinner
	hfModeConfirm           // step 3: confirmation panel with size estimate
	hfModeAddError          // off-ramp from estimating: surface error, allow add-anyway
)

// hfEstimateMsg carries the result of a hf.Tree() projection back into the
// model. Either ok+files or err is set.
type hfEstimateMsg struct {
	owner string
	name  string
	files []hf.FileEntry
	err   error
}

// hfSavedMsg signals the manifest write returned. err is nil on success.
type hfSavedMsg struct{ err error }

// hfListModel owns the entire HF Models flow: the configured-models list and
// the linear add-a-model wizard (input → estimate → confirm → save).
type hfListModel struct {
	manifestPath    string
	models          []config.HFModel
	cursor          int
	width           int
	height          int
	lightBackground bool

	mode    hfMode
	back    bool   // signal to parent: return to main menu
	added   string // transient success message ("added X (Y estimated)")
	listErr string

	// add-flow state
	addInput   textinput.Model
	addErr     string
	spinner    spinner.Model
	estimating bool

	// step 2/3 results
	pendingOwner string
	pendingName  string
	pendingFiles []hf.FileEntry
	pendingBytes int64
	pendingLFS   int
	estimateErr  string // populated if Tree() failed; user can add-anyway
}

func newHFListModel(manifestPath string) hfListModel {
	manifest, _ := config.LoadManifest(manifestPath)
	models := []config.HFModel{}
	if manifest != nil {
		models = manifest.HFModels
	}

	in := textinput.New()
	in.Placeholder = "owner/name (e.g. openai-community/gpt2)"
	in.CharLimit = 200
	in.SetWidth(fallbackWidth - 10)

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = styleAccent

	return hfListModel{
		manifestPath: manifestPath,
		models:       models,
		addInput:     in,
		spinner:      sp,
	}
}

func (m hfListModel) Init() tea.Cmd { return nil }

func (m hfListModel) withDimensions(width, height int) hfListModel {
	if width > 0 {
		m.width = width
		m.addInput.SetWidth(max(20, width-18))
	}
	if height > 0 {
		m.height = height
	}
	return m
}

func (m hfListModel) Update(msg tea.Msg) (hfListModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.withDimensions(msg.Width, msg.Height), nil

	case spinner.TickMsg:
		if !m.estimating {
			return m, nil
		}
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case hfEstimateMsg:
		// Drop stale results that arrived after the user navigated away.
		if msg.owner != m.pendingOwner || msg.name != m.pendingName {
			return m, nil
		}
		m.estimating = false
		if msg.err != nil {
			m.estimateErr = msg.err.Error()
			m.mode = hfModeAddError
			return m, nil
		}
		m.pendingFiles = msg.files
		m.pendingBytes, m.pendingLFS = hf.EstimateSize(msg.files)
		m.mode = hfModeConfirm
		return m, nil

	case hfSavedMsg:
		if msg.err != nil {
			m.addErr = msg.err.Error()
			m.mode = hfModeConfirm
			return m, nil
		}
		// Reload models and snap back to the list.
		if mf, err := config.LoadManifest(m.manifestPath); err == nil {
			m.models = mf.HFModels
		}
		size := ""
		if m.pendingBytes > 0 {
			size = formatBytes(m.pendingBytes) + " estimated"
		} else {
			size = "no estimate"
		}
		m.added = fmt.Sprintf("%s added %s/%s (%s)", emojiHF, m.pendingOwner, m.pendingName, size)
		m.resetAddState()
		m.mode = hfModeList
		return m, nil

	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	if m.mode == hfModeAddInput {
		return m.updateAddInput(msg)
	}
	return m, nil
}

func (m hfListModel) updateAddInput(msg tea.Msg) (hfListModel, tea.Cmd) {
	prev := m.addInput.Value()
	var cmd tea.Cmd
	m.addInput, cmd = m.addInput.Update(msg)
	if m.addInput.Value() != prev {
		m.addErr = ""
	}
	return m, cmd
}

func (m hfListModel) handleKey(msg tea.KeyPressMsg) (hfListModel, tea.Cmd) {
	switch m.mode {
	case hfModeList:
		switch msg.String() {
		case "esc":
			m.back = true
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.models)-1 {
				m.cursor++
			}
		case "a":
			m.added = ""
			m.listErr = ""
			m.mode = hfModeAddInput
			m.addInput.SetValue("")
			m.addErr = ""
			cmd := m.addInput.Focus()
			return m, cmd
		case "e":
			if len(m.models) == 0 {
				return m, nil
			}
			cur := m.models[m.cursor]
			err := config.ToggleHFModel(m.manifestPath, cur.Owner, cur.Name)
			if err != nil {
				m.listErr = err.Error()
				return m, nil
			}
			if mf, err := config.LoadManifest(m.manifestPath); err == nil {
				m.models = mf.HFModels
			}
		}

	case hfModeAddInput:
		switch msg.String() {
		case "esc":
			m.resetAddState()
			m.mode = hfModeList
			return m, nil
		case "enter":
			owner, name, err := splitHFOwnerName(m.addInput.Value())
			if err != nil {
				m.addErr = err.Error()
				return m, nil
			}
			m.addErr = ""
			m.pendingOwner = owner
			m.pendingName = name
			m.estimating = true
			m.mode = hfModeEstimating
			return m, tea.Batch(m.spinner.Tick, fetchHFEstimate(owner, name))
		default:
			return m.updateAddInput(msg)
		}

	case hfModeEstimating:
		if msg.String() == "esc" {
			// Abandon the in-flight estimate; if it lands later we drop it
			// because pendingOwner/pendingName won't match.
			m.estimating = false
			m.pendingOwner = ""
			m.pendingName = ""
			m.mode = hfModeAddInput
			cmd := m.addInput.Focus()
			return m, cmd
		}

	case hfModeConfirm:
		switch msg.String() {
		case "esc":
			m.resetAddState()
			m.mode = hfModeList
			return m, nil
		case "enter":
			return m, m.saveCmd()
		}

	case hfModeAddError:
		switch msg.String() {
		case "esc":
			m.mode = hfModeAddInput
			cmd := m.addInput.Focus()
			return m, cmd
		case "enter":
			// Add anyway with no estimate.
			m.pendingFiles = nil
			m.pendingBytes = 0
			m.pendingLFS = 0
			return m, m.saveCmd()
		}
	}
	return m, nil
}

func (m *hfListModel) resetAddState() {
	m.addInput.SetValue("")
	m.addInput.Blur()
	m.pendingOwner = ""
	m.pendingName = ""
	m.pendingFiles = nil
	m.pendingBytes = 0
	m.pendingLFS = 0
	m.estimateErr = ""
	m.addErr = ""
	m.estimating = false
}

// saveCmd persists the pending model to the manifest. The post-save UI
// transition is handled in Update by hfSavedMsg.
func (m hfListModel) saveCmd() tea.Cmd {
	owner := m.pendingOwner
	name := m.pendingName
	manifestPath := m.manifestPath
	return func() tea.Msg {
		entry := config.HFModel{Owner: owner, Name: name, Enabled: true}
		return hfSavedMsg{err: config.AddHFModel(manifestPath, entry)}
	}
}

// fetchHFEstimate runs hf.Tree off the UI goroutine with a bounded timeout.
func fetchHFEstimate(owner, name string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		files, err := hf.Tree(ctx, owner, name, "main")
		return hfEstimateMsg{owner: owner, name: name, files: files, err: err}
	}
}

// splitHFOwnerName parses "owner/name", trimming whitespace and rejecting any
// further slashes, embedded whitespace, or empty halves. Mirrors the manifest-
// side validateHFModel guard so the UI surfaces the same constraints.
func splitHFOwnerName(raw string) (owner, name string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("enter a model in owner/name form")
	}
	parts := strings.Split(raw, "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("expected exactly one '/' between owner and name")
	}
	owner = strings.TrimSpace(parts[0])
	name = strings.TrimSpace(parts[1])
	if owner == "" || name == "" {
		return "", "", fmt.Errorf("owner and name must both be non-empty")
	}
	if strings.ContainsAny(owner, " \t") || strings.ContainsAny(name, " \t") {
		return "", "", fmt.Errorf("owner/name must not contain whitespace")
	}
	return owner, name, nil
}

// hints returns the bottom-bar key cues for the current mode.
func (m hfListModel) hints() []string {
	switch m.mode {
	case hfModeAddInput:
		return []string{"enter check size", "esc cancel"}
	case hfModeEstimating:
		return []string{"esc cancel"}
	case hfModeConfirm:
		return []string{"enter add", "esc cancel"}
	case hfModeAddError:
		return []string{"enter add anyway", "esc back"}
	default:
		return []string{"a add", "e enable/disable", "s sync", "esc back", "q quit"}
	}
}

// View renders whichever mode is current. The host frame/hint bar is added
// by app.go via the standard layout helper.
func (m hfListModel) View() string {
	switch m.mode {
	case hfModeAddInput:
		return m.viewAddInput()
	case hfModeEstimating:
		return m.viewEstimating()
	case hfModeConfirm:
		return m.viewConfirm()
	case hfModeAddError:
		return m.viewAddError()
	default:
		return m.viewList()
	}
}

func (m hfListModel) viewList() string {
	lines := []string{
		styleTitle.Render("✦ " + emojiHF + " HF Models"),
		"",
	}

	if len(m.models) == 0 {
		lines = append(lines,
			styleDim.Render("  No HuggingFace models configured yet."),
			"",
			styleDim.Render("  Press ")+styleAccent.Render("a")+styleDim.Render(" to add one — packrat will project the"),
			styleDim.Render("  download size before you confirm."),
		)
	} else {
		for i, mod := range m.models {
			cursor := "  "
			nameStyle := styleNormal
			statusStyle := styleEnabled
			status := "●"
			if !mod.Enabled {
				statusStyle = styleDisabled
				status = "○"
				nameStyle = styleDim
			}
			if i == m.cursor {
				cursor = styleAccent.Render("▸ ")
				nameStyle = styleSelected
			}
			lines = append(lines,
				fmt.Sprintf("%s%s %s", cursor, statusStyle.Render(status), nameStyle.Render(mod.DisplayName())),
			)
		}
	}

	if m.added != "" {
		lines = append(lines, "", styleSuccess.Render("  ✓ "+m.added))
	}
	if m.listErr != "" {
		lines = append(lines, "", styleError.Render("  ✗ "+m.listErr))
	}

	return strings.Join(lines, "\n")
}

func (m hfListModel) viewAddInput() string {
	lines := []string{
		styleTitle.Render("✦ Add HuggingFace Model"),
		"",
		styleFieldLabel.Render("  Repository"),
		"  " + m.addInput.View(),
		"",
		styleDim.Render("  Public HF model repository (will be mirrored via git+LFS)"),
	}

	// Live preview the parsed owner/name so the user sees what packrat will
	// query before committing. Empty values render as faint placeholders.
	if owner, name, err := splitHFOwnerName(m.addInput.Value()); err == nil {
		lines = append(lines,
			"",
			styleFieldLabel.Render("  Will fetch"),
			"  "+styleAccent.Render("https://huggingface.co/"+owner+"/"+name),
		)
	}

	if m.addErr != "" {
		lines = append(lines, "", styleError.Render("  ✗ "+m.addErr))
	}
	return strings.Join(lines, "\n")
}

func (m hfListModel) viewEstimating() string {
	target := m.pendingOwner + "/" + m.pendingName
	lines := []string{
		styleTitle.Render("✦ " + emojiHF + " " + target),
		"",
		"  " + m.spinner.View() + "  " + styleDim.Render("Checking model size on huggingface.co…"),
	}
	return strings.Join(lines, "\n")
}

func (m hfListModel) viewAddError() string {
	target := m.pendingOwner + "/" + m.pendingName
	lines := []string{
		styleTitle.Render("✦ " + emojiHF + " " + target),
		"",
		styleError.Render("  ✗ " + m.estimateErr),
		"",
		styleDim.Render("  Press ") + styleAccent.Render("enter") + styleDim.Render(" to add without an estimate, or ") +
			styleAccent.Render("esc") + styleDim.Render(" to go back."),
	}
	return strings.Join(lines, "\n")
}

// viewConfirm is the centrepiece of the flow — the bordered, padded panel
// that surfaces the projected download size before the user commits.
func (m hfListModel) viewConfirm() string {
	target := emojiHF + "  " + m.pendingOwner + "/" + m.pendingName

	bodyW := 46 // panel content width — fits typical 80-col terminals comfortably
	if cw := m.width - 12; cw > 0 && cw < bodyW {
		bodyW = cw
	}
	if bodyW < 30 {
		bodyW = 30
	}

	files := len(m.pendingFiles)
	sizeStr := formatBytes(m.pendingBytes)

	titleRow := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(colorWhite)).Render(target)
	rule := styleDim.Render(strings.Repeat("─", bodyW))

	rows := []string{
		titleRow,
		rule,
		"",
		hfRow("Files", fmt.Sprintf("%d", files), bodyW),
		hfRow("LFS files", fmt.Sprintf("%d", m.pendingLFS), bodyW),
		hfRow("Total", sizeStr, bodyW),
		"",
		hfSizeBar(m.pendingBytes, bodyW),
	}

	if m.pendingBytes > 5<<30 {
		rows = append(rows,
			"",
			styleDim.Render("Heads up: this is a large download."),
		)
	}

	rows = append(rows,
		"",
		rule,
		styleDim.Render("[enter] confirm   [esc] cancel"),
	)

	if m.addErr != "" {
		rows = append(rows, "", styleError.Render("✗ "+m.addErr))
	}

	border := lipgloss.LightDark(!m.lightBackground)(lipgloss.Color(colorBorder), lipgloss.Color(colorAmber))
	panel := hfPanelStyle.BorderForeground(border).Width(bodyW + 2).Render(strings.Join(rows, "\n"))

	// Centre the panel inside the available content width.
	cw := m.width - 8
	if cw < bodyW+4 {
		cw = bodyW + 4
	}
	return lipgloss.PlaceHorizontal(cw, lipgloss.Center, panel)
}

// hfRow renders a single label/value line inside the confirmation panel,
// padded to bodyW so the values right-align uniformly.
func hfRow(label, value string, bodyW int) string {
	left := styleDim.Render(label)
	right := styleAccent.Render(value)
	pad := bodyW - lipgloss.Width(left) - lipgloss.Width(right)
	if pad < 1 {
		pad = 1
	}
	return left + strings.Repeat(" ", pad) + right
}

// hfSizeBar renders a horizontal bar that fills proportionally to the size,
// colour-coded green/yellow/red against 1 GB / 10 GB thresholds. Capped at
// 30 cells; track uses a dim character so it's visible even when empty.
func hfSizeBar(bytes int64, bodyW int) string {
	const cap = 30
	width := cap
	if bodyW < cap {
		width = bodyW
	}
	if width < 4 {
		width = 4
	}

	const (
		oneGB = int64(1) << 30
		tenGB = int64(10) << 30
	)
	// Frame: full bar = 20 GB. Anything beyond pegs at 100%.
	const fullScale = int64(20) << 30
	frac := float64(bytes) / float64(fullScale)
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	filled := int(float64(width) * frac)
	if bytes > 0 && filled < 1 {
		filled = 1
	}

	bar := strings.Repeat("█", filled)
	track := strings.Repeat("░", width-filled)

	var styledBar string
	switch {
	case bytes < oneGB:
		styledBar = hfSizeBarGreen.Render(bar)
	case bytes < tenGB:
		styledBar = hfSizeBarYellow.Render(bar)
	default:
		styledBar = hfSizeBarRed.Render(bar)
	}
	return styledBar + hfSizeBarTrack.Render(track)
}
