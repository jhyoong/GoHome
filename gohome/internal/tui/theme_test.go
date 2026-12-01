package tui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/jhyoong/GoHome/gohome/internal/config"
)

func resetTheme(t *testing.T) {
	t.Helper()
	saved := tlTheme
	t.Cleanup(func() { tlTheme = saved })
}

func TestSetTheme_AppliesColors(t *testing.T) {
	resetTheme(t)
	m := New(nil, "main")
	m.SetTheme(config.ThemeConfig{Selection: "plum", InlineCodeHighlights: "#112233"})
	if bg := tlTheme.SelectionBand.GetBackground(); bg != lipgloss.Color("#3a2440") {
		t.Errorf("SelectionBand bg = %v", bg)
	}
	if bg := tlTheme.InlineCode.GetBackground(); bg != lipgloss.Color("#112233") {
		t.Errorf("InlineCode bg = %v", bg)
	}
	if n := len(m.sessions["main"].Timeline); n != 0 {
		t.Errorf("valid theme added %d timeline entries", n)
	}
}

func TestSetTheme_InvalidAddsNotice(t *testing.T) {
	resetTheme(t)
	m := New(nil, "main")
	m.SetTheme(config.ThemeConfig{Selection: "pinkish"})
	tl := m.sessions["main"].Timeline
	if len(tl) != 1 || tl[0].Kind != KindNotice || tl[0].Text != `theme.selection: unknown colour "pinkish", using navy` {
		t.Errorf("timeline = %+v", tl)
	}
}
