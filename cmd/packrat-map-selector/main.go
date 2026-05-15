package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/georgebuilds/packrat/internal/ui"
)

func main() {
	mapModel := ui.NewOSMMapModel(36.1540, -95.9928, 12)

	p := tea.NewProgram(mapModel, tea.WithAltScreen())
	finalModel, err := p.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if m, ok := finalModel.(ui.OSMMapModel); ok && m.Selection != nil {
		fmt.Printf("Selected region:\n")
		fmt.Printf("  Min: %.4f°N, %.4f°W\n", m.Selection.MinLat, -m.Selection.MinLng)
		fmt.Printf("  Max: %.4f°N, %.4f°W\n", m.Selection.MaxLat, -m.Selection.MaxLng)
		fmt.Printf("  Area: %.1f km²\n", m.Selection.AreaKm2())
	}
}
