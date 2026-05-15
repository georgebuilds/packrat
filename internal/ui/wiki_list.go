package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/wiki"
)

type wikiMode int

const (
	wikiModeList wikiMode = iota
	wikiModeSearch
	wikiModeSearchResults
	wikiModeArticleView
)

// ---------------------------------------------------------------------------
// Messages
// ---------------------------------------------------------------------------

type searchResultsMsg struct {
	results []wiki.SearchResult
	err     error
}

type articleFetchedMsg struct {
	title string
	text  string
	err   error
}

type wikiPageSavedMsg struct {
	err error
}

// ---------------------------------------------------------------------------
// Model
// ---------------------------------------------------------------------------

type wikiListModel struct {
	manifestPath string
	pages        []config.WikiPage
	cursor       int
	width        int
	height       int

	mode wikiMode
	back bool // signals parent to return to menu

	// search
	searchInput   textinput.Model
	searching     bool
	searchResults []wiki.SearchResult
	searchCursor  int
	searchErr     error

	// article
	articleViewport viewport.Model
	articleTitle    string
	articleURL      string
	articleLoading  bool
	articleErr      error
	articleSaved    bool
	articleSaveErr  error
}

func newWikiListModel(manifestPath string) wikiListModel {
	manifest, _ := config.LoadManifest(manifestPath)
	pages := []config.WikiPage{}
	if manifest != nil {
		pages = manifest.WikiPages
	}

	si := textinput.New()
	si.Placeholder = "Search Wikipedia…"
	si.CharLimit = 200
	si.Width = fallbackWidth - 10

	vp := viewport.New(fallbackWidth-8, 20)

	return wikiListModel{
		manifestPath:    manifestPath,
		pages:           pages,
		searchInput:     si,
		articleViewport: vp,
	}
}

func (m wikiListModel) Init() tea.Cmd {
	return nil
}

func (m wikiListModel) Update(msg tea.Msg) (wikiListModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		vpW := wikiViewportW(msg.Width)
		m.searchInput.Width = vpW
		// Always resize the viewport, not just when an article is shown —
		// otherwise resizing while reading later (after navigating away and
		// back) leaves the viewport at its initial 80×20 dimensions.
		m.articleViewport.Width = vpW
		m.articleViewport.Height = wikiViewportH(msg.Height)
		return m, nil

	case searchResultsMsg:
		m.searching = false
		m.searchErr = msg.err
		m.searchResults = msg.results
		m.searchCursor = 0
		if msg.err == nil {
			m.mode = wikiModeSearchResults
		}
		return m, nil

	case articleFetchedMsg:
		m.articleLoading = false
		m.articleErr = msg.err
		if msg.err == nil {
			m.articleTitle = msg.title
			m.articleURL = wiki.ArticleURL(msg.title)
			m.articleSaved = false
			m.articleSaveErr = nil
			vpW := wikiViewportW(m.width)
			vpH := wikiViewportH(m.height)
			m.articleViewport = viewport.New(vpW, vpH)
			m.articleViewport.SetContent(wordWrap(msg.text, vpW))
			m.mode = wikiModeArticleView
		}
		return m, nil

	case wikiPageSavedMsg:
		m.articleSaveErr = msg.err
		if msg.err == nil {
			m.articleSaved = true
			if manifest, err := config.LoadManifest(m.manifestPath); err == nil {
				m.pages = manifest.WikiPages
			}
		}
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	return m, nil
}

func (m wikiListModel) handleKey(msg tea.KeyMsg) (wikiListModel, tea.Cmd) {
	switch m.mode {
	case wikiModeList:
		switch msg.String() {
		case "esc":
			m.back = true
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.pages)-1 {
				m.cursor++
			}
		case "s":
			m.mode = wikiModeSearch
			m.searchInput.SetValue("")
			m.searchErr = nil
			m.searchInput.Focus()
			return m, textinput.Blink
		}

	case wikiModeSearch:
		switch msg.String() {
		case "esc":
			m.mode = wikiModeList
			m.searchInput.Blur()
		case "enter":
			query := strings.TrimSpace(m.searchInput.Value())
			if query == "" {
				return m, nil
			}
			m.searching = true
			m.searchErr = nil
			return m, func() tea.Msg {
				results, err := wiki.Search(query, 10)
				return searchResultsMsg{results, err}
			}
		default:
			var cmd tea.Cmd
			m.searchInput, cmd = m.searchInput.Update(msg)
			return m, cmd
		}

	case wikiModeSearchResults:
		switch msg.String() {
		case "esc":
			m.mode = wikiModeSearch
			m.searchInput.Focus()
			return m, textinput.Blink
		case "up", "k":
			if m.searchCursor > 0 {
				m.searchCursor--
			}
		case "down", "j":
			if m.searchCursor < len(m.searchResults)-1 {
				m.searchCursor++
			}
		case "enter":
			if m.searchCursor < len(m.searchResults) {
				title := m.searchResults[m.searchCursor].Title
				m.articleLoading = true
				m.articleErr = nil
				return m, func() tea.Msg {
					text, err := wiki.FetchArticle(title)
					return articleFetchedMsg{title, text, err}
				}
			}
		}

	case wikiModeArticleView:
		switch msg.String() {
		case "esc":
			m.mode = wikiModeSearchResults
		case "a":
			if !m.articleSaved {
				return m, m.saveToManifest()
			}
		default:
			var cmd tea.Cmd
			m.articleViewport, cmd = m.articleViewport.Update(msg)
			return m, cmd
		}
	}

	return m, nil
}

func (m wikiListModel) saveToManifest() tea.Cmd {
	manifestPath := m.manifestPath
	title := m.articleTitle
	articleURL := m.articleURL
	return func() tea.Msg {
		manifest, err := config.LoadManifest(manifestPath)
		if err != nil {
			return wikiPageSavedMsg{err}
		}
		for _, p := range manifest.WikiPages {
			if p.URL == articleURL {
				return wikiPageSavedMsg{fmt.Errorf("%q is already in your manifest", title)}
			}
		}
		manifest.WikiPages = append(manifest.WikiPages, config.WikiPage{
			URL:     articleURL,
			Name:    title,
			Enabled: true,
		})
		return wikiPageSavedMsg{config.WriteManifest(manifestPath, manifest)}
	}
}

// hints returns the hint bar strings for the current mode.
func (m wikiListModel) hints() []string {
	switch m.mode {
	case wikiModeSearch:
		return []string{"enter search", "esc cancel"}
	case wikiModeSearchResults:
		return []string{"enter view", "↑↓ navigate", "esc back"}
	case wikiModeArticleView:
		return []string{"j/k scroll", "a add", "esc back"}
	default:
		return []string{"s search", "esc back", "q quit"}
	}
}

// ---------------------------------------------------------------------------
// Views
// ---------------------------------------------------------------------------

func (m wikiListModel) View() string {
	switch m.mode {
	case wikiModeSearch:
		return m.viewSearch()
	case wikiModeSearchResults:
		return m.viewSearchResults()
	case wikiModeArticleView:
		return m.viewArticle()
	default:
		return m.viewList()
	}
}

func (m wikiListModel) viewList() string {
	lines := []string{
		styleTitle.Render("✦ Wikipedia Pages"),
		"",
	}

	if len(m.pages) == 0 {
		lines = append(lines,
			styleDim.Render("  No Wikipedia pages configured yet."),
			"",
			styleDim.Render("  Press ")+styleAccent.Render("s")+styleDim.Render(" to search and add pages."),
		)
		return strings.Join(lines, "\n")
	}

	for i, page := range m.pages {
		cursor := "  "
		nameStyle := styleNormal
		statusStyle := styleEnabled
		status := "●"
		if !page.Enabled {
			statusStyle = styleDisabled
			status = "○"
			nameStyle = styleDim
		}
		if i == m.cursor {
			cursor = styleAccent.Render("▸ ")
			nameStyle = styleSelected
		}
		lines = append(lines,
			fmt.Sprintf("%s%s %s", cursor, statusStyle.Render(status), nameStyle.Render(page.Name)),
		)
	}

	return strings.Join(lines, "\n")
}

func (m wikiListModel) viewSearch() string {
	lines := []string{
		styleTitle.Render("✦ Wikipedia Search"),
		"",
		styleFieldLabel.Render("  Query"),
		"  " + m.searchInput.View(),
	}

	if m.searching {
		lines = append(lines, "", styleDim.Render("  Searching…"))
	} else if m.searchErr != nil {
		lines = append(lines, "", styleError.Render("  ✗ "+m.searchErr.Error()))
	}

	return strings.Join(lines, "\n")
}

func (m wikiListModel) viewSearchResults() string {
	lines := []string{
		styleTitle.Render("✦ Search Results"),
		"",
	}

	if m.articleLoading {
		lines = append(lines, styleDim.Render("  Loading article…"))
		return strings.Join(lines, "\n")
	}

	if m.articleErr != nil {
		lines = append(lines, styleError.Render("  ✗ "+m.articleErr.Error()), "")
	}

	if len(m.searchResults) == 0 {
		lines = append(lines, styleDim.Render("  No results found."))
		return strings.Join(lines, "\n")
	}

	for i, r := range m.searchResults {
		cursor := "  "
		titleStyle := styleNormal
		if i == m.searchCursor {
			cursor = styleAccent.Render("▸ ")
			titleStyle = styleSelected
		}
		lines = append(lines, cursor+titleStyle.Render(r.Title))
		if r.Snippet != "" {
			lines = append(lines, "    "+styleDim.Render(truncRunes(r.Snippet, 80)))
		}
	}

	return strings.Join(lines, "\n")
}

func (m wikiListModel) viewArticle() string {
	var b strings.Builder

	b.WriteString(styleTitle.Render("✦ " + m.articleTitle))
	b.WriteString("\n")
	b.WriteString(styleDim.Render(m.articleURL))
	b.WriteString("\n\n")

	if m.articleSaved {
		b.WriteString(styleSuccess.Render("  ✓ Added to manifest") + "\n\n")
	} else if m.articleSaveErr != nil {
		b.WriteString(styleError.Render("  ✗ "+m.articleSaveErr.Error()) + "\n\n")
	}

	b.WriteString(m.articleViewport.View())

	return b.String()
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// wikiViewportW returns the viewport content width for the given terminal width.
// Frame: border (2) + padding left+right (6) = 8 cols overhead.
func wikiViewportW(termW int) int {
	w := termW - 8
	if w < 20 {
		return 20
	}
	return w
}

// wikiViewportH returns the viewport height for the given terminal height.
// Frame: border (2) + padding top+bottom (2) = 4 rows.
// Hint bar: 1 row.
// Article header: title + url + blank = 3 rows.
// Status line (saved/err): 2 rows reserved.
func wikiViewportH(termH int) int {
	h := termH - 10
	if h < 5 {
		return 5
	}
	return h
}

// wordWrap wraps text at word boundaries to fit within width columns.
func wordWrap(text string, width int) string {
	if width <= 0 {
		return text
	}
	var b strings.Builder
	for _, para := range strings.Split(text, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			b.WriteByte('\n')
			continue
		}
		lineLen := 0
		for i, w := range words {
			if i > 0 && lineLen+1+len(w) > width {
				b.WriteByte('\n')
				lineLen = 0
			} else if i > 0 {
				b.WriteByte(' ')
				lineLen++
			}
			b.WriteString(w)
			lineLen += len(w)
		}
		b.WriteByte('\n')
	}
	return b.String()
}
