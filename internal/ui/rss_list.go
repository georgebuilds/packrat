package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/georgebuilds/packrat/internal/config"
)

type rssListModel struct {
	manifestPath string
	feeds        []config.Feed
	cursor       int
}

func newRSSListModel(manifestPath string) rssListModel {
	manifest, _ := config.LoadManifest(manifestPath)
	feeds := []config.Feed{}
	if manifest != nil {
		feeds = manifest.Feeds
	}
	return rssListModel{
		manifestPath: manifestPath,
		feeds:        feeds,
	}
}

func (m rssListModel) Init() tea.Cmd {
	return nil
}

func (m rssListModel) Update(msg tea.Msg) (rssListModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.feeds)-1 {
				m.cursor++
			}
		}
	}
	return m, nil
}

func (m rssListModel) View() string {
	if len(m.feeds) == 0 {
		return strings.Join([]string{
			styleTitle.Render("✦ RSS Feeds"),
			"",
			styleDim.Render("  No RSS feeds configured yet."),
			"",
			styleDim.Render("  Add feeds to ") + styleAccent.Render("~/.packrat/packrat.toml"),
		}, "\n")
	}

	lines := []string{
		styleTitle.Render("✦ RSS Feeds"),
		"",
	}

	for i, feed := range m.feeds {
		cursor := "  "
		nameStyle := styleNormal
		statusStyle := styleEnabled
		status := "●"
		if !feed.Enabled {
			statusStyle = styleDisabled
			status = "○"
			nameStyle = styleDim
		}
		if i == m.cursor {
			cursor = styleAccent.Render("▸ ")
			nameStyle = styleSelected
		}
		feedType := feed.Type
		if feedType == "" {
			feedType = "rss"
		}
		lines = append(lines,
			fmt.Sprintf("%s%s %s  %s", cursor, statusStyle.Render(status), nameStyle.Render(feed.Name), styleDim.Render("("+feedType+")")),
		)
	}

	return strings.Join(lines, "\n")
}
