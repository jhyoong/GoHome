package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestMouseHintText(t *testing.T) {
	cases := []struct{ term, goos, want string }{
		{"iTerm.app", "darwin", "Hold Option to select text"},
		{"vscode", "darwin", "Hold Option to select text (needs VS Code setting terminal.integrated.macOptionClickForcesSelection, or use /mouse)"},
		{"vscode", "windows", "Hold Shift to select text"},
		{"Apple_Terminal", "darwin", "Hold Fn to select text"},
		{"", "windows", "Hold Shift to select text"},
		{"ghostty", "darwin", "Hold Shift to select text"},
		{"", "darwin", "Hold Shift to select text"},
		{"WezTerm", "linux", "Hold Shift to select text"},
	}
	for _, c := range cases {
		if got := mouseHintText(c.term, c.goos); got != c.want {
			t.Errorf("%s/%s: got %q want %q", c.term, c.goos, got, c.want)
		}
	}
}

// Wheel events keep scrolling the chat after a pause: there is no idle timer
// that turns capture off any more.
func TestWheelAfterPauseStillScrolls(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	cursor := m.cursor

	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	if m.chat.IsAutoScroll() {
		t.Fatal("wheel up should stop auto-scroll")
	}
	_, cmd := m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	if cmd != nil {
		t.Error("wheel event must not schedule any command")
	}
	if !m.mouseActive || !m.mouseEnabled {
		t.Error("mouse capture must stay on")
	}
	if m.cursor != cursor {
		t.Errorf("cursor moved: %d -> %d", cursor, m.cursor)
	}
}

func TestMouseSlashStatusText(t *testing.T) {
	m := New(nil, "main")
	m.termProgram, m.goos = "iTerm.app", "darwin"
	m.mouseEnabled = false
	m.handleSlashCommand("/mouse")
	want := "Mouse tracking ON (wheel scrolls; hold Option to select text)"
	if m.statusMsg != want {
		t.Errorf("got %q want %q", m.statusMsg, want)
	}
}
