package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/georgebuilds/packrat/internal/scheduler"
)

type settingsModel struct {
	storageBase    string
	scheduleStatus *scheduler.Status
	cursor         int
	options        []string
	err            error
}

func newSettingsModel(storageBase string) settingsModel {
	return settingsModel{
		storageBase: storageBase,
		options: []string{
			"Disabled",
			"Every 6 hours",
			"Every 12 hours",
			"Daily",
			"Weekly",
		},
	}
}

type scheduleStatusMsg struct {
	status *scheduler.Status
	err    error
}

func (m settingsModel) Init() tea.Cmd {
	return func() tea.Msg {
		status, err := scheduler.Detect()
		return scheduleStatusMsg{status, err}
	}
}

func (m settingsModel) Update(msg tea.Msg) (settingsModel, tea.Cmd) {
	switch msg := msg.(type) {
	case scheduleStatusMsg:
		m.err = msg.err
		m.scheduleStatus = msg.status
		if m.scheduleStatus != nil && m.scheduleStatus.Enabled {
			switch m.scheduleStatus.Interval {
			case "6h":
				m.cursor = 1
			case "12h":
				m.cursor = 2
			case "daily":
				m.cursor = 3
			case "weekly":
				m.cursor = 4
			}
		}
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.options)-1 {
				m.cursor++
			}
		case "enter", " ":
			return m, m.applySchedule()
		}
	}

	return m, nil
}

func (m settingsModel) applySchedule() tea.Cmd {
	cursor := m.cursor
	return func() tea.Msg {
		var err error
		if cursor == 0 {
			err = scheduler.Disable()
		} else {
			err = scheduler.Enable(intervalForOption(cursor))
		}
		if err != nil {
			return scheduleStatusMsg{nil, err}
		}
		status, _ := scheduler.Detect()
		return scheduleStatusMsg{status, nil}
	}
}

func intervalForOption(index int) string {
	switch index {
	case 1:
		return "6h"
	case 2:
		return "12h"
	case 3:
		return "daily"
	case 4:
		return "weekly"
	default:
		return "daily"
	}
}

func (m settingsModel) View() string {
	var b strings.Builder

	b.WriteString(styleTitle.Render("✦ Settings"))
	b.WriteString("\n\n")

	if m.storageBase != "" {
		b.WriteString(styleFieldLabel.Render("Storage") + "  " + styleAccent.Render(m.storageBase) + "\n\n")
	}

	b.WriteString(styleFieldLabel.Render("Automatic Sync") + "\n\n")

	if m.err != nil {
		b.WriteString(styleError.Render(fmt.Sprintf("  ✗ %v", m.err)) + "\n\n")
	}

	if m.scheduleStatus != nil && m.scheduleStatus.Enabled {
		b.WriteString(styleSuccess.Render(fmt.Sprintf("  ✓ Currently scheduled: %s", m.scheduleStatus.Schedule)) + "\n\n")
	}

	for i, opt := range m.options {
		cursor := "  "
		if i == m.cursor {
			cursor = styleAccent.Render(" ▸")
		}

		indicator := "○"
		if m.isSelected(i) {
			indicator = styleSuccess.Render("◉")
		}

		line := fmt.Sprintf("%s %s %s", cursor, indicator, opt)
		if i == m.cursor {
			line = fmt.Sprintf("%s %s %s", cursor, indicator, styleSelected.Render(opt))
		}

		b.WriteString(line + "\n")
	}

	return b.String()
}

func (m settingsModel) isSelected(index int) bool {
	if m.scheduleStatus == nil {
		return false
	}
	if index == 0 {
		return !m.scheduleStatus.Enabled
	}
	return m.scheduleStatus.Enabled && m.scheduleStatus.Interval == intervalForOption(index)
}
