package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var (
	chipNormal = lipgloss.NewStyle().Padding(0, 1)
)

// chipFocused styles the focused session chip like a selected timeline entry.
func chipFocused() lipgloss.Style {
	return tlTheme.SelectionBand.Inherit(tlTheme.SelectionMarker).Padding(0, 1)
}

// sessionStrip renders the top single line showing the focused session and
// chips for every session in order.
func (m *Model) sessionStrip() string {
	var sb strings.Builder
	sb.WriteString("Session: ")

	for i, id := range m.order {
		if i > 0 {
			sb.WriteString(" ")
		}
		sv := m.sessions[id]
		var state string
		switch {
		case sv.InFlight:
			state = "running"
		case sv.Depth > 0 && !sv.Completed:
			state = "returning"
		default:
			state = "done"
		}
		label := sv.Title + " " + state
		if id == m.focused {
			sb.WriteString(chipFocused().Render(label))
		} else {
			sb.WriteString(chipNormal.Render(label))
		}
	}

	return sb.String()
}
