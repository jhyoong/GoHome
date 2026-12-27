package tui

import (
	"time"

	"charm.land/lipgloss/v2"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const spinnerInterval = 80 * time.Millisecond

var spinnerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))

var cancelHint = "  " + lipgloss.NewStyle().Faint(true).Render("(Esc Esc to cancel)")

type spinnerTickMsg struct{}

func renderSpinner(frame int, msg string, cancellable bool, width int) string {
	hint := ""
	if cancellable {
		hint = cancelHint
	}
	if room := width - 2 - VisualWidth(hint); width > 0 && VisualWidth(msg) > room && room > 1 {
		msg = TruncateText(msg, room-1) + "…"
	}
	line := spinnerStyle.Render(spinnerFrames[frame%len(spinnerFrames)]) + " " + msg + hint
	if width > 0 {
		line = TruncateText(line, width)
	}
	return line
}
