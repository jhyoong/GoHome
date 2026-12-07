package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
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

	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	m.Update(wheelFlushMsg{})
	if m.chat.IsAutoScroll() {
		t.Fatal("wheel up should stop auto-scroll")
	}
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	m.Update(wheelFlushMsg{})
	if !m.mouseEnabled || m.View().MouseMode != tea.MouseModeCellMotion {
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

func TestWheelEventsCombined(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	sv := m.Sessions()["main"]
	for i := 0; i < 80; i++ {
		sv.Timeline = append(sv.Timeline, TimelineEntry{Kind: KindUser, Text: fmt.Sprintf("msg %d", i)})
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.chat.DisableAutoScroll(m.winW)
	m.chat.ScrollUp(30)
	start := m.chat.ScrollTop()

	up := tea.MouseWheelMsg{Button: tea.MouseWheelUp}
	_, cmd := m.Update(up)
	if cmd == nil {
		t.Fatal("first wheel event should schedule a flush")
	}
	for i := 0; i < 2; i++ {
		if _, cmd := m.Update(up); cmd != nil {
			t.Errorf("event %d should not schedule another flush", i+2)
		}
	}
	if m.chat.ScrollTop() != start {
		t.Fatal("scroll must wait for the flush")
	}
	m.Update(wheelFlushMsg{})
	if got := m.chat.ScrollTop(); got != start-9 {
		t.Errorf("ScrollTop = %d, want %d", got, start-9)
	}
	if m.wheelDelta != 0 || m.wheelPending {
		t.Error("flush must clear delta and pending")
	}

	before := m.chat.ScrollTop()
	m.Update(up)
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	m.Update(wheelFlushMsg{})
	if got := m.chat.ScrollTop(); got != before {
		t.Errorf("up+down moved ScrollTop %d -> %d", before, got)
	}
}
