package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const (
	colorAmber  = "#F4A261"
	colorGreen  = "#52B788"
	colorMuted  = "#8D99AE"
	colorError  = "#E76F51"
	colorBorder = "#495057"
	colorWhite  = "#E9ECEF"

	// fallbackWidth is used before the first WindowSizeMsg arrives.
	fallbackWidth = 80
)

var (
	styleDivider = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorBorder))

	styleTitle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorAmber)).
			Bold(true)

	styleSubtitle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorMuted))

	styleDim = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorMuted))

	styleAccent = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorAmber))

	styleSuccess = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorGreen)).
			Bold(true)

	styleError = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorError))

	styleSelected = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorAmber)).
			Bold(true)

	styleNormal = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorWhite))

	styleHint = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorMuted))

	styleTree = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorGreen))

	styleFieldLabel = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorMuted)).
			Bold(true)

	styleEnabled = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorGreen))

	styleDisabled = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorMuted))

	styleStepNum = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorAmber)).
			Bold(true)

	// HF confirmation-panel styles. The panel is a centred rounded-border box
	// (matching the OSM map's selection panel and the global search overlay)
	// with an inset title row, key/value body, and a colour-coded size bar.
	hfPanelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.AdaptiveColor{Light: colorBorder, Dark: colorAmber}).
			Padding(1, 3)

	hfSizeBarGreen = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorGreen))

	hfSizeBarYellow = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorAmber))

	hfSizeBarRed = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorError))

	hfSizeBarTrack = lipgloss.NewStyle().
			Foreground(lipgloss.Color(colorBorder))

	// menuCardBorderDim is the border color for an unselected menu card.
	// Adaptive so dim grey reads well against both light and dark terminals.
	menuCardBorderDim = lipgloss.AdaptiveColor{Light: colorBorder, Dark: colorBorder}

	// menuCardBorderSelected uses the accent (amber) on both themes — this is
	// the same accent used for ▸ cursors and the OSM panel's border.
	menuCardBorderSelected = lipgloss.AdaptiveColor{Light: colorAmber, Dark: colorAmber}

	// menuCardLabelSelected is brighter (and bold) for the selected card so
	// the card's label pops alongside the accent border.
	menuCardLabelSelected = lipgloss.NewStyle().
				Foreground(lipgloss.AdaptiveColor{Light: colorAmber, Dark: colorAmber}).
				Bold(true)

	menuCardLabelNormal = lipgloss.NewStyle().
				Foreground(lipgloss.AdaptiveColor{Light: colorWhite, Dark: colorWhite}).
				Bold(true)

	menuCardSubtitle = lipgloss.NewStyle().
				Foreground(lipgloss.AdaptiveColor{Light: colorMuted, Dark: colorMuted})

	menuCardEmoji = lipgloss.NewStyle().Bold(true)
)

// menuCardStyle returns the lipgloss style for one main-menu card.
// selected drives border + label color; height fixes card vertical size
// so all cards in a row align.
func menuCardStyle(selected bool, width, height int) lipgloss.Style {
	border := menuCardBorderDim
	if selected {
		border = menuCardBorderSelected
	}
	st := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		Padding(1, 2).
		Width(width)
	if height > 0 {
		st = st.Height(height)
	}
	return st
}

// divider returns a horizontal rule scaled to w characters.
func divider(w int) string {
	if w <= 0 {
		w = fallbackWidth
	}
	return styleDivider.Render(strings.Repeat("─", w))
}

func hintBar(keys ...string) string {
	var s string
	for i, k := range keys {
		if i > 0 {
			s += styleDim.Render(" · ")
		}
		s += styleHint.Render(k)
	}
	return lipgloss.NewStyle().PaddingLeft(1).Render(s)
}
