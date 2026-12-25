package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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

func TestSetTheme_ReachesDrawnEntries(t *testing.T) {
	resetTheme(t)
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.SetTheme(config.ThemeConfig{InlineCodeHighlights: "#112233"})
	oldSeq := codeSeq()

	text := "Run `first` now.\n\nThen run `second` too.\n\nThe last `part` is"
	reply := TimelineEntry{Kind: KindAssistant, Text: text}
	child := m.getOrCreateSession("main-sub-1", 1)
	child.Timeline = []TimelineEntry{reply}
	main := m.mainSession()
	main.Timeline = []TimelineEntry{reply}
	for range 40 {
		main.Timeline = append(main.Timeline, TimelineEntry{Kind: KindUser, Text: "next"})
	}
	main.Timeline = append(main.Timeline, reply)

	draw := func(id string) string {
		m.setFocus(id)
		m.View()
		var b strings.Builder
		for i := range m.sessions[id].Timeline {
			b.WriteString(strings.Join(m.sessions[id].Timeline[i].cachedLines, "\n"))
		}
		return b.String()
	}
	for id, want := range map[string]int{"main": 6, "main-sub-1": 3} {
		if n := strings.Count(draw(id), oldSeq); n != want {
			t.Fatalf("%s: %d code spans before the change, want %d", id, n, want)
		}
	}
	if main.Timeline[0].md.doneRaw == 0 {
		t.Fatal("no markdown block is cached")
	}

	m.SetTheme(config.ThemeConfig{InlineCodeHighlights: "#445566"})
	for id, want := range map[string]int{"main": 6, "main-sub-1": 3} {
		out := draw(id)
		if strings.Contains(out, oldSeq) || strings.Count(out, codeSeq()) != want {
			t.Errorf("%s keeps the old theme: %d old, %d new code spans", id, strings.Count(out, oldSeq), strings.Count(out, codeSeq()))
		}
	}

	first := &main.Timeline[0].cachedLines[0]
	draw("main")
	if &main.Timeline[0].cachedLines[0] != first {
		t.Error("an entry is drawn again without a theme change")
	}
}

func codeSeq() string {
	seq, _, _ := strings.Cut(tlTheme.InlineCode.Render("x"), "x")
	return seq
}
