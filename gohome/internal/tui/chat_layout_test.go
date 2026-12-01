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
