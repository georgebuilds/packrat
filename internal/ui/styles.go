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
)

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
