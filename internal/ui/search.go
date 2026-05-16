package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/georgebuilds/packrat/internal/config"
)

// searchKind identifies which manifest collection a SearchResult came from.
// The kind drives the result's emoji, the destination state, and the cursor
// index used to highlight the row in the destination list.
type searchKind int

const (
	searchKindRepo searchKind = iota
	searchKindIPFS
	searchKindWiki
	searchKindRSS
	searchKindOSM
	searchKindHF
)

// SearchResult is one match surfaced by the global search overlay.
//
// Index is the position in the underlying manifest slice; the host model uses
// it to position the cursor when routing into a list screen.
type SearchResult struct {
	Kind     searchKind
	Name     string // display name (host/owner/repo, page title, feed name…)
	Subtitle string // secondary line — typically the URL
	Index    int
}

// SearchModel is a self-contained Bubbletea model for the global search
// overlay. It performs case-insensitive substring matching against name and
// URL across every searchable manifest collection.
type SearchModel struct {
	manifest *config.Manifest
	all      []SearchResult // pre-built corpus, never re-walked

	input   textinput.Model
	results []SearchResult
	cursor  int
}

// NewSearchModel builds a search model over the given manifest. A nil
// manifest is allowed; the overlay just shows "no matches" until results
// would otherwise appear.
func NewSearchModel(manifest *config.Manifest) SearchModel {
	in := textinput.New()
	in.Placeholder = "Search archives…"
	in.CharLimit = 200
	in.Focus()

	m := SearchModel{
		manifest: manifest,
		input:    in,
	}
	m.all = buildCorpus(manifest)
	m.results = m.all // empty query = show everything
	return m
}

// buildCorpus snapshots every searchable manifest entry into a flat
// []SearchResult. Built once at overlay open so subsequent keystrokes only
// filter — they never re-walk the manifest.
func buildCorpus(mf *config.Manifest) []SearchResult {
	if mf == nil {
		return nil
	}
	var out []SearchResult
	for i, r := range mf.Repos {
		out = append(out, SearchResult{
			Kind:     searchKindRepo,
			Name:     repoDisplayName(r.URL),
			Subtitle: r.URL,
			Index:    i,
		})
	}
	for i, s := range mf.Snapshots {
		name := s.Name
		if name == "" {
			name = s.URL
		}
		out = append(out, SearchResult{
			Kind:     searchKindIPFS,
			Name:     name,
			Subtitle: s.URL,
			Index:    i,
		})
	}
	for i, p := range mf.WikiPages {
		name := p.Name
		if name == "" {
			name = p.URL
		}
		out = append(out, SearchResult{
			Kind:     searchKindWiki,
			Name:     name,
			Subtitle: p.URL,
			Index:    i,
		})
	}
	for i, f := range mf.Feeds {
		name := f.Name
		if name == "" {
			name = f.URL
		}
		out = append(out, SearchResult{
			Kind:     searchKindRSS,
			Name:     name,
			Subtitle: f.URL,
			Index:    i,
		})
	}
	for i, region := range mf.OSMRegions {
		out = append(out, SearchResult{
			Kind:     searchKindOSM,
			Name:     region.Name,
			Subtitle: region.Source,
			Index:    i,
		})
	}
	for i, h := range mf.HFModels {
		out = append(out, SearchResult{
			Kind:     searchKindHF,
			Name:     h.DisplayName(),
			Subtitle: "huggingface.co/" + h.Owner + "/" + h.Name,
			Index:    i,
		})
	}
	return out
}

// Init returns the input-blink command so the textinput cursor blinks while
// the overlay is up.
func (m SearchModel) Init() tea.Cmd {
	return textinput.Blink
}

// Update handles input keystrokes (filtering as the user types) and cursor
// navigation through the result list. Enter and esc are intercepted by the
// host model in app.go.
func (m SearchModel) Update(msg tea.Msg) (SearchModel, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "up":
			if m.cursor > 0 {
				m.cursor--
			}
			return m, nil
		case "down":
			if m.cursor < len(m.results)-1 {
				m.cursor++
			}
			return m, nil
		}
	}

	prev := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != prev {
		m.results = filterResults(m.all, m.input.Value())
		m.cursor = 0
	}
	return m, cmd
}

// Selected returns the currently highlighted result, or false if there are
// no results to select.
func (m SearchModel) Selected() (SearchResult, bool) {
	if m.cursor < 0 || m.cursor >= len(m.results) {
		return SearchResult{}, false
	}
	return m.results[m.cursor], true
}

// View renders the overlay body, sized to fit within contentW columns.
// The host model wraps this in a frame and adds the hint bar.
func (m SearchModel) View(contentW int) string {
	lines := []string{
		styleTitle.Render("✦ Search"),
		"",
		divider(contentW),
		"",
		"  " + m.input.View(),
		"",
	}

	if len(m.results) == 0 {
		lines = append(lines, styleDim.Render("  No matches"))
		return strings.Join(lines, "\n")
	}

	// Two-column layout: emoji+name on the left, dim subtitle on the right.
	// Pad with lipgloss.Width because emoji are wide.
	nameW := contentW / 2
	if nameW < 20 {
		nameW = 20
	}

	for i, r := range m.results {
		emoji := emojiForKind(r.Kind) + " "
		name := truncRunes(r.Name, nameW-lipgloss.Width(emoji)-4)

		var nameStyled string
		if i == m.cursor {
			nameStyled = styleSelected.Render(name)
		} else {
			nameStyled = styleNormal.Render(name)
		}
		left := emoji + nameStyled

		subW := contentW - lipgloss.Width(left) - 6
		if subW < 10 {
			subW = 10
		}
		subtitle := styleDim.Render(truncRunesMid(r.Subtitle, subW))

		pad := contentW - lipgloss.Width(left) - lipgloss.Width(subtitle) - 6
		if pad < 1 {
			pad = 1
		}

		var cursor string
		if i == m.cursor {
			cursor = styleAccent.Render(" ▸ ")
		} else {
			cursor = "   "
		}
		lines = append(lines, cursor+left+strings.Repeat(" ", pad)+subtitle)
	}

	return strings.Join(lines, "\n")
}

// emojiForKind returns the source-type emoji for a search hit. Kept in sync
// with the menu emojis declared in app.go.
func emojiForKind(k searchKind) string {
	switch k {
	case searchKindRepo:
		return emojiRepos
	case searchKindIPFS:
		return emojiIPFS
	case searchKindWiki:
		return emojiWiki
	case searchKindRSS:
		return emojiRSS
	case searchKindOSM:
		return emojiMaps
	case searchKindHF:
		return emojiHF
	}
	return " "
}

// filterResults returns the entries whose name or subtitle contains q
// (case-insensitive). An empty query returns all entries unchanged so the
// overlay shows the full archive on first open.
func filterResults(all []SearchResult, q string) []SearchResult {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return all
	}
	var out []SearchResult
	for _, r := range all {
		if strings.Contains(strings.ToLower(r.Name), q) ||
			strings.Contains(strings.ToLower(r.Subtitle), q) {
			out = append(out, r)
		}
	}
	return out
}
