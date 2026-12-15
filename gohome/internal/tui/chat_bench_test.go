package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// benchTimeline builds n mixed entries: user, markdown assistant, tool with a
// multi-line result, thinking and stats.
func benchTimeline(n int) []TimelineEntry {
	tl := make([]TimelineEntry, 0, n)
	for i := 0; len(tl) < n; i++ {
		tl = append(tl,
			TimelineEntry{Kind: KindUser, Text: fmt.Sprintf("please look at file %d and fix it", i)},
			TimelineEntry{Kind: KindThinking, Text: "thinking about it\nmore thoughts here"},
			TimelineEntry{Kind: KindAssistant, Text: "## Plan\n\n- first **item** with `code`\n- second item that is long enough to wrap around the line " + strings.Repeat("word ", 30)},
			TimelineEntry{Kind: KindTool, ToolName: "shell", Text: "ls -la", Status: "success",
				ToolResult: strings.Repeat("line of tool output\n", 12)},
			TimelineEntry{Kind: KindStats, TurnStats: &TurnStatsData{TPS: 10, TurnStats: agent.TurnStats{OutputTokens: 100, InputTokens: 1000}}},
		)
	}
	return tl[:n]
}

// BenchmarkSelectedTallEntry renders a frame with the cursor on a 1000-line
// expanded tool entry, as on every spinner tick or wheel flush.
func BenchmarkSelectedTallEntry(b *testing.B) {
	tl := []TimelineEntry{{Kind: KindTool, ToolName: "shell", Text: "ls -la", Status: "success",
		Expanded: true, ToolResult: strings.Repeat("line of tool output\n", 1000)}}
	c := &ChatComponent{timeline: &tl, autoScroll: true, maxHeight: 30, cursor: 0}
	c.Render(120)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Render(120)
	}
}

func BenchmarkWheelStep(b *testing.B) {
	tl := benchTimeline(2000)
	c := &ChatComponent{timeline: &tl, autoScroll: true, maxHeight: 30, cursor: -1}
	c.Render(120)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.ScrollToBottom()
		c.DisableAutoScroll(120)
		c.ScrollUp(3)
		c.Render(120)
	}
}
