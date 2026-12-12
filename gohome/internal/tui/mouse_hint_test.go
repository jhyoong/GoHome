package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The mouse hint follows the model's clock, not the wall clock.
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
