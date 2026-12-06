package tui

import (
	"strings"
	"testing"
)

func TestChat_SeparatorRule(t *testing.T) {
	cases := []struct {
		kind, last string
		want       bool
	}{
		{KindAssistant, KindAssistant, true},
		{KindAssistant, KindThinking, false},
		{KindStats, KindTool, false},
		{KindTool, KindAssistant, true},
		{KindThinking, KindUser, true},
	}
	for _, c := range cases {
		if got := needsSeparator(c.kind, c.last); got != c.want {
			t.Errorf("needsSeparator(%q, %q) = %v, want %v", c.kind, c.last, got, c.want)
		}
	}
}

func renderOne(e TimelineEntry, width int) []string {
	tl := []TimelineEntry{e}
	c := &ChatComponent{timeline: &tl, autoScroll: true, maxHeight: 0, cursor: -1}
	return c.Render(width)
}

func TestChat_UserPromptLayout(t *testing.T) {
	lines := renderOne(TimelineEntry{Kind: KindUser, Text: "hello"}, 40)
	if got := StripAnsi(lines[0]); !strings.HasPrefix(got, "  > hello") {
		t.Errorf("line 0 = %q", got)
	}
}

func TestChat_AssistantMarker(t *testing.T) {
	lines := renderOne(TimelineEntry{Kind: KindAssistant, Text: strings.Repeat("word ", 30)}, 40)
	if got := StripAnsi(lines[0]); !strings.HasPrefix(got, "  ● ") {
		t.Errorf("line 0 = %q", got)
	}
	if len(lines) < 2 {
		t.Fatalf("expected wrapping, got %q", lines)
	}
	for _, l := range lines[1:] {
		if got := StripAnsi(l); !strings.HasPrefix(got, "    ") {
			t.Errorf("continuation = %q, want 4-space indent", got)
		}
	}
}

func TestChat_ThinkingMarker(t *testing.T) {
	lines := renderOne(TimelineEntry{Kind: KindThinking, Text: "Let me reason\nmore"}, 60)
	got := StripAnsi(lines[0])
	if !strings.HasPrefix(got, "  ✻ ") || !strings.Contains(got, "enter to expand") {
		t.Errorf("line 0 = %q", got)
	}
}

func TestChat_NoticeMarker(t *testing.T) {
	lines := renderOne(TimelineEntry{Kind: KindNotice, Text: "Context is 82% full"}, 60)
	got := StripAnsi(lines[0])
	if !strings.HasPrefix(got, "  ! ") || strings.Contains(got, "[notice]") {
		t.Errorf("line 0 = %q", got)
	}
}

func TestChat_CountLinesMatchesRender(t *testing.T) {
	tl := mixedTimeline()
	c := &ChatComponent{timeline: &tl, autoScroll: true, maxHeight: 0, cursor: -1}
	if got, want := c.countLines(80), len(c.Render(80)); got != want {
		t.Errorf("countLines = %d, len(Render) = %d", got, want)
	}
}

// mixedTimeline returns one of each entry kind for layout tests.
func mixedTimeline() []TimelineEntry {
	return []TimelineEntry{
		{Kind: KindUser, Text: "fix the test"},
		{Kind: KindThinking, Text: "thinking\nmore"},
		{Kind: KindAssistant, Text: "First part."},
		{Kind: KindAssistant, Text: "Second part."},
		{Kind: KindNotice, Text: "a notice"},
		{Kind: KindStats, TurnStats: &TurnStatsData{TPS: 10, OutputTokens: 100, InputTokens: 1000}},
	}
}

// manualLayout walks the timeline the way the old countLines did.
func manualLayout(c *ChatComponent, width int) (starts []int, total int) {
	hasOutput := false
	last := ""
	for i := range *c.timeline {
		e := &(*c.timeline)[i]
		n := len(c.renderEntry(e, width))
		if n > 0 && hasOutput && needsSeparator(e.Kind, last) {
			total++
		}
		starts = append(starts, total)
		total += n
		if n > 0 {
			hasOutput = true
			last = e.Kind
		}
	}
	return starts, total
}

func TestLayoutMatchesCountLines(t *testing.T) {
	tl := append(mixedTimeline(), TimelineEntry{Kind: KindAssistant, Text: ""}, TimelineEntry{Kind: KindUser, Text: strings.Repeat("long ", 40)})
	c := &ChatComponent{timeline: &tl, autoScroll: true, cursor: -1}
	for _, w := range []int{40, 80, 120} {
		l := c.layout(w)
		starts, total := manualLayout(c, w)
		if l.total != total {
			t.Errorf("width %d: total = %d, want %d", w, l.total, total)
		}
		for i := range starts {
			if l.starts[i] != starts[i] {
				t.Errorf("width %d: starts[%d] = %d, want %d", w, i, l.starts[i], starts[i])
			}
		}
	}
}

func TestLayoutRecomputesFromChangedEntry(t *testing.T) {
	tl := make([]TimelineEntry, 10)
	for i := range tl {
		tl[i] = TimelineEntry{Kind: KindAssistant, Text: "entry"}
	}
	c := &ChatComponent{timeline: &tl, autoScroll: true, cursor: -1}
	before := append([]int(nil), c.layout(80).starts...)
	tl[5].Text += "\n\nmore\n\ntext"
	l := c.layout(80)
	if l.from != 5 {
		t.Errorf("recount started at %d, want 5", l.from)
	}
	for i := 0; i < 5; i++ {
		if l.starts[i] != before[i] {
			t.Errorf("starts[%d] changed: %d -> %d", i, before[i], l.starts[i])
		}
	}
	if _, total := manualLayout(c, 80); l.total != total {
		t.Errorf("total = %d, want %d", l.total, total)
	}
}

func TestLayoutRebuildsOnWidthChange(t *testing.T) {
	tl := []TimelineEntry{{Kind: KindAssistant, Text: strings.Repeat("word ", 40)}, {Kind: KindUser, Text: "hi"}}
	c := &ChatComponent{timeline: &tl, autoScroll: true, cursor: -1}
	w80 := c.layout(80).total
	l := c.layout(60)
	_, want := manualLayout(c, 60)
	if l.total != want || l.width != 60 || l.total == w80 {
		t.Errorf("total = %d (width %d), want %d (80 gave %d)", l.total, l.width, want, w80)
	}
}

func TestLayoutEntryAt(t *testing.T) {
	l := &chatLayout{starts: []int{0, 3, 3, 8}, counts: []int{2, 0, 4, 1}, sepBefore: []bool{false, false, true, true}, total: 9}
	cases := []struct{ line, idx, off int }{{0, 0, 0}, {1, 0, 1}, {2, 0, 2}, {3, 2, 0}, {6, 2, 3}, {7, 2, 4}, {8, 3, 0}, {50, 3, 42}}
	for _, c := range cases {
		if idx, off := l.entryAt(c.line); idx != c.idx || off != c.off {
			t.Errorf("entryAt(%d) = %d,%d want %d,%d", c.line, idx, off, c.idx, c.off)
		}
	}
}
