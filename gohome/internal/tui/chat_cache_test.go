package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestCacheKeyCoversEveryDrawnField(t *testing.T) {
	keyed := map[string]func(*TimelineEntry){
		"Kind":        func(e *TimelineEntry) { e.Kind = "other" },
		"Text":        func(e *TimelineEntry) { e.Text = "other" },
		"Images":      func(e *TimelineEntry) { e.Images = []string{"[image a.png]"} },
		"ToolName":    func(e *TimelineEntry) { e.ToolName = "other" },
		"ToolResult":  func(e *TimelineEntry) { e.ToolResult = "other" },
		"Expanded":    func(e *TimelineEntry) { e.Expanded = !e.Expanded },
		"Status":      func(e *TimelineEntry) { e.Status = "error" },
		"DiffPreview": func(e *TimelineEntry) { e.DiffPreview = "1  + x" },
		"Note":        func(e *TimelineEntry) { e.Note = "other" },
		"Duration":    func(e *TimelineEntry) { e.Duration = time.Second },
		"TurnStats":   func(e *TimelineEntry) { e.TurnStats = &TurnStatsData{TPS: 1} },
		"Subagent":    func(e *TimelineEntry) { e.Subagent = &subagentInfo{Tools: 1} },
	}
	notDrawn := map[string]func(*TimelineEntry){
		"ToolUseID":      func(e *TimelineEntry) { e.ToolUseID = "other" },
		"Skip":           func(e *TimelineEntry) { e.Skip = common.SkipDenied },
		"hasResult":      func(e *TimelineEntry) { e.hasResult = true },
		"ChildSessionID": func(e *TimelineEntry) { e.ChildSessionID = "other" },
		"streamTail":     func(e *TimelineEntry) { e.streamTail = "\x1b[" },
		"stream":         func(e *TimelineEntry) { e.stream = new(strings.Builder) },
		"md":             func(e *TimelineEntry) { e.md = &mdStream{width: 7} },
		"cachedLines":    func(e *TimelineEntry) { e.cachedLines = []string{"old"} },
		"cachedKey":      func(e *TimelineEntry) { e.cachedKey.width = 7 },
	}
	c := NewChat(nil, 0)
	entries := func() []TimelineEntry {
		return []TimelineEntry{
			{Kind: KindUser, Text: "hello"}, {Kind: KindAssistant, Text: "hello"}, {Kind: KindThinking, Text: "a\nb"},
			{Kind: KindTool, ToolName: "shell", Text: `{"command":"ls"}`, ToolResult: "a\nb", Status: "success"},
			{Kind: KindTool, ToolName: "subagent", Text: `{"task":"t"}`, Subagent: &subagentInfo{Task: "t"}},
			{Kind: KindNotice, Text: "n"}, {Kind: KindStats, TurnStats: &TurnStatsData{TPS: 5}},
		}
	}
	for field := range reflect.TypeFor[TimelineEntry]().Fields() {
		change, inKey := keyed[field.Name]
		if !inKey {
			change = notDrawn[field.Name]
		}
		if change == nil {
			t.Errorf("%s: say in this test whether the field is drawn", field.Name)
			continue
		}
		for _, e := range entries() {
			key, lines := e.cacheKey(80), c.renderEntry(&e, 80)
			change(&e)
			if inKey && e.cacheKey(80) == key {
				t.Errorf("%s of a %s entry is not in the cache key", field.Name, e.Kind)
			}
			if !inKey && (e.cacheKey(80) != key || !slices.Equal(c.renderEntry(&e, 80), lines)) {
				t.Errorf("%s of a %s entry changes the drawing", field.Name, e.Kind)
			}
		}
	}
}
