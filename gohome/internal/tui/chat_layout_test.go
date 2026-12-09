package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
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
		{sepSubagent, sepSubagent, false},
		{sepSubagent, KindTool, true},
		{KindTool, sepSubagent, true},
		{KindStats, sepSubagent, false},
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
		{Kind: KindStats, TurnStats: &TurnStatsData{TPS: 10, TurnStats: agent.TurnStats{OutputTokens: 100, InputTokens: 1000}}},
	}
}

// manualLayout walks the timeline the way the old countLines did.
func manualLayout(c *ChatComponent, width int) (starts []int, total int) {
	hasOutput := false
	last := ""
	for i := range *c.timeline {
		e := &(*c.timeline)[i]
		n := len(c.renderEntry(e, width))
		if n > 0 && hasOutput && needsSeparator(sepKind(e), last) {
			total++
		}
		starts = append(starts, total)
		total += n
		if n > 0 {
			hasOutput = true
			last = sepKind(e)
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

func scrollTestChat(n int) (*ChatComponent, *[]TimelineEntry) {
	tl := make([]TimelineEntry, n)
	for i := range tl {
		tl[i] = TimelineEntry{Kind: KindAssistant, Text: fmt.Sprintf("entry%d ", i) + strings.Repeat("word ", 60)}
	}
	c := NewChat(&tl, 10)
	return c, &tl
}

func topEntry(c *ChatComponent, width int) (int, int) {
	c.Render(width)
	return c.lay.entryAt(c.scrollTop)
}

func TestResizeKeepsTopEntry(t *testing.T) {
	c, _ := scrollTestChat(50)
	lay := c.layout(120)
	c.Render(120)
	target := lay.starts[20] + 1
	c.ScrollUp(c.lay.total) // leave auto-scroll
	c.ScrollDown(target)
	if i, off := topEntry(c, 120); i != 20 || off != 1 {
		t.Fatalf("before resize: entry %d line %d", i, off)
	}
	i, off := topEntry(c, 60)
	want := 1
	if n := c.lay.counts[20]; want > n-1 {
		want = n - 1
	}
	if i != 20 || off != want {
		t.Errorf("after resize: entry %d line %d, want 20 line %d", i, off, want)
	}
}

func TestScrollStateRoundTrip(t *testing.T) {
	c, _ := scrollTestChat(50)
	lay := c.layout(120)
	c.Render(120)
	c.ScrollUp(c.lay.total)
	c.ScrollDown(lay.starts[20])
	c.Render(120)
	s := c.ScrollState()
	if s.Auto || s.Entry != 20 {
		t.Fatalf("state = %+v", s)
	}

	d, _ := scrollTestChat(50)
	d.SetScrollState(s)
	if i, _ := topEntry(d, 60); i != 20 {
		t.Errorf("restored top entry = %d, want 20", i)
	}

	d.SetScrollState(chatScroll{Entry: 999, Line: 999})
	d.Render(60)
	lay = d.lay
	if got := lay.starts[49] + lay.counts[49] - 1; d.scrollTop != min(got, lay.total-10) {
		t.Errorf("clamped scrollTop = %d", d.scrollTop)
	}

	d.SetScrollState(chatScroll{Entry: 5, Line: 999})
	if i, off := topEntry(d, 60); i != 5 || off != d.lay.counts[5]-1 {
		t.Errorf("line clamp: entry %d line %d", i, off)
	}
}

func TestScrollAfterSetScrollState(t *testing.T) {
	c, _ := scrollTestChat(50)
	c.Render(120)
	lay := c.lay
	c.SetScrollState(chatScroll{Entry: 20, Line: 0})
	c.ScrollUp(3)
	c.Render(120)
	if want := lay.starts[20] - 3; c.scrollTop != want {
		t.Errorf("scrollTop = %d, want %d", c.scrollTop, want)
	}

	// No layout yet (fresh timeline pointer): scrolling still counts.
	d, _ := scrollTestChat(50)
	d.SetScrollState(chatScroll{Entry: 20})
	d.ScrollUp(3)
	d.Render(120)
	if want := lay.starts[20] - 3; d.scrollTop != want {
		t.Errorf("no-layout scrollTop = %d, want %d", d.scrollTop, want)
	}
}

func TestModelResizeKeepsTopEntry(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	sv := m.Sessions()["main"]
	for i := 0; i < 50; i++ {
		sv.Timeline = append(sv.Timeline, TimelineEntry{Kind: KindAssistant, Text: fmt.Sprintf("entry%d ", i) + strings.Repeat("word ", 60)})
	}
	m.View()
	for i := 0; i < 5; i++ {
		m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
		m.Update(wheelFlushMsg{})
	}
	m.View()
	if m.chat.IsAutoScroll() {
		t.Fatal("still auto-scrolling")
	}
	lay := m.chat.lay
	before, _ := lay.entryAt(m.chat.scrollTop)

	m.View() // plain re-render must not rebuild the layout
	if m.chat.lay != lay || m.chat.lay.from != len(sv.Timeline) {
		t.Errorf("layout rebuilt on same-width render (from=%d)", m.chat.lay.from)
	}

	m.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	m.View()
	after, _ := m.chat.lay.entryAt(m.chat.scrollTop)
	if after != before {
		t.Errorf("top entry %d -> %d after resize", before, after)
	}
}
