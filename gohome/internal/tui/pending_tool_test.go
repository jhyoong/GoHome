package tui

import (
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

func toolResultEv(id, content string) agent.Event {
	return agent.Event{Kind: agent.EventToolResult, SessionID: "main",
		Result: &agent.ToolResult{ToolUseID: id, Content: content}}
}

// A tool that returned empty output is done. A later result with an empty ID
// must not fill that entry in again.
func TestEmptyResultEntryIsNotWaiting(t *testing.T) {
	m := sizedModel(80, 24)
	sv := m.sessions["main"]
	sv.Timeline = append(sv.Timeline,
		TimelineEntry{Kind: KindTool, ToolName: "read", ToolUseID: "a", Status: "pending"},
		TimelineEntry{Kind: KindTool, ToolName: "read", ToolUseID: "b", Status: "pending"},
	)
	m.Update(AgentEventMsg{SessionID: "main", Ev: toolResultEv("b", "")})
	m.Update(AgentEventMsg{SessionID: "main", Ev: toolResultEv("", "late")})

	tl := m.sessions["main"].Timeline
	if tl[1].ToolResult != "" {
		t.Errorf("entry b result = %q, want it to stay empty", tl[1].ToolResult)
	}
	if tl[0].ToolResult != "late" {
		t.Errorf("entry a result = %q, want the late result", tl[0].ToolResult)
	}
}

func TestPendingToolEntrySkipsEntryWithResult(t *testing.T) {
	entries := []TimelineEntry{
		{Kind: KindTool, ToolUseID: "a"},
		{Kind: KindTool, ToolUseID: "b", hasResult: true},
	}
	if got := pendingToolEntry(entries, ""); got != &entries[0] {
		t.Errorf("got %v, want the first entry", got)
	}
}
