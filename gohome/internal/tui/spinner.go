package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

const spinnerInterval = 80 * time.Millisecond

var spinnerStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))

type spinnerTickMsg struct{}

type SpinnerComponent struct {
	frame    int
	active   bool
	message  string
	onCancel func()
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
	s.ClearOnCancel()
}

func (s *SpinnerComponent) SetOnCancel(fn func()) { s.onCancel = fn }
func (s *SpinnerComponent) ClearOnCancel()        { s.onCancel = nil }

func (s *SpinnerComponent) HandleInput(msg tea.KeyMsg) tea.Cmd {
	if msg.Type == tea.KeyEsc && s.onCancel != nil {
		s.onCancel()
	}
	return nil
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
	hint := ""
	if s.onCancel != nil {
		hint = "  " + lipgloss.NewStyle().Faint(true).Render("(Esc Esc to cancel)")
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

func SpinnerTickCmd() tea.Cmd {
	return tea.Tick(spinnerInterval, func(time.Time) tea.Msg {
		return spinnerTickMsg{}
	})
}
