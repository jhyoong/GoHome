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

type SpinnerComponent struct {
	frame   int
	active  bool
	message string
	noHint  bool // leave out cancelHint
}

func NewSpinner() *SpinnerComponent {
	return &SpinnerComponent{}
}

func (s *SpinnerComponent) Start(message string) {
	s.active = true
	s.message = message
	s.frame = 0
}

func (s *SpinnerComponent) Stop() {
	s.active = false
}

func (s *SpinnerComponent) SetMessage(msg string) {
	s.message = msg
}

func (s *SpinnerComponent) Tick() {
	s.frame = (s.frame + 1) % len(spinnerFrames)
}

func (s *SpinnerComponent) Active() bool {
	return s.active
}

func (s *SpinnerComponent) Render(width int) []string {
	if !s.active {
		return nil
	}
	frame := spinnerFrames[s.frame%len(spinnerFrames)]
	hint := cancelHint
	if s.noHint {
		hint = ""
	}
	// A long message is cut so the line fits and the hint stays.
	msg := s.message
	if room := width - 2 - VisualWidth(hint); width > 0 && VisualWidth(msg) > room && room > 1 {
		msg = TruncateText(msg, room-1) + "…"
	}
	line := spinnerStyle.Render(frame) + " " + msg + hint
	if width > 0 {
		line = TruncateText(line, width)
	}
	return []string{line}
}
