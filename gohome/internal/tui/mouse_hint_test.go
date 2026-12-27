package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestMouseHintUsesModelClock(t *testing.T) {
	m := sizedModel(200, 24)
	clock := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return clock }
	hint := mouseHintText(m.termProgram, m.goos)

	m.Update(tea.MouseClickMsg{Button: tea.MouseLeft})
	if bar := m.statusBar(); !strings.Contains(bar, hint) {
		t.Fatalf("hint not shown after click: %q", bar)
	}
	clock = clock.Add(4 * time.Second)
	if bar := m.statusBar(); strings.Contains(bar, hint) {
		t.Errorf("hint still shown after 4s: %q", bar)
	}
}

func TestSecondClickKeepsTheMouseHint(t *testing.T) {
	m := sizedModel(200, 24)
	clock := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return clock }
	hint := mouseHintText(m.termProgram, m.goos)
	click := tea.MouseClickMsg{Button: tea.MouseLeft}

	m.Update(click)
	clock = clock.Add(2 * time.Second)
	m.Update(click)
	clock = clock.Add(time.Second)
	m.Update(mouseHintExpiredMsg{})
	if bar := m.statusBar(); !strings.Contains(bar, hint) {
		t.Errorf("the timer of the first click removed the hint of the second: %q", bar)
	}
}
