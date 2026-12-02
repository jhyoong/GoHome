package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// startThreeSubagentCalls submits a message on the main session and adds
// three pending subagent tool entries t1, t2, t3 from one assistant message.
func startThreeSubagentCalls(t *testing.T) *Model {
	t.Helper()
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	typeRunes(m, "go")
	pressKey(m, tea.KeyEnter)
	for _, id := range []string{"t1", "t2", "t3"} {
		m.Update(agentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind: agent.EventToolCallDone, SessionID: "main",
			ToolName: "subagent", ToolCallID: id, InputJSON: `{"task":"` + id + `"}`,
		}})
	}
	return m
}

// startChild sends EventSessionStarted for childID, linked to toolUseID.
func startChild(m *Model, childID, toolUseID string) {
	m.Update(agentEventMsg{SessionID: childID, Ev: agent.Event{
		Kind: agent.EventSessionStarted, SessionID: childID,
		ParentSessionID: "main", ToolCallID: toolUseID,
	}})
}

// childOf returns the ChildSessionID of the main tool entry toolUseID.
func childOf(t *testing.T, m *Model, toolUseID string) string {
	t.Helper()
	for _, e := range m.sessions["main"].Timeline {
		if e.Kind == KindTool && !e.Shadow && e.ToolUseID == toolUseID {
			return e.ChildSessionID
		}
	}
	t.Fatalf("no tool entry %s", toolUseID)
	return ""
}

// TestSubagentLinkByToolUseID checks that each child links to the subagent
// entry whose tool_use ID started it, not to the last unlinked entry.
func TestSubagentLinkByToolUseID(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")
	if got := childOf(t, m, "t1"); got != "main-sub-1" {
		t.Fatalf("t1 child = %q, want main-sub-1", got)
	}
	for _, id := range []string{"t2", "t3"} {
		if got := childOf(t, m, id); got != "" {
			t.Errorf("%s child = %q, want unlinked", id, got)
		}
	}
	startChild(m, "main-sub-2", "t2")
	startChild(m, "main-sub-3", "t3")
	for i, id := range []string{"t1", "t2", "t3"} {
		want := []string{"main-sub-1", "main-sub-2", "main-sub-3"}[i]
		if got := childOf(t, m, id); got != want {
			t.Errorf("%s child = %q, want %s", id, got, want)
		}
	}
}

// TestSubagentShadowsUnderOwnEntry checks that a child's tool calls appear
// as shadow entries directly under its own subagent entry.
func TestSubagentShadowsUnderOwnEntry(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")
	m.Update(agentEventMsg{SessionID: "main-sub-1", Ev: agent.Event{
		Kind: agent.EventToolCallDone, SessionID: "main-sub-1",
		ToolName: "read", ToolCallID: "c1", InputJSON: `{"path":"a"}`,
	}})
	tl := m.sessions["main"].Timeline
	for i, e := range tl {
		if e.Shadow && e.ToolUseID == "c1" {
			if i == 0 || tl[i-1].ToolUseID != "t1" {
				t.Fatalf("shadow c1 at %d not directly under t1 (prev = %q)", i, tl[i-1].ToolUseID)
			}
			return
		}
	}
	t.Fatal("no shadow entry for c1")
}

// TestSubagentLinkFallbackOldestFirst checks that without a tool_use ID the
// child links to the oldest unlinked subagent entry, since calls run in order.
func TestSubagentLinkFallbackOldestFirst(t *testing.T) {
	m := startThreeSubagentCalls(t)
	sendEvent(m, "main-sub-1", agent.EventSessionStarted)
	if got := childOf(t, m, "t1"); got != "main-sub-1" {
		t.Fatalf("t1 child = %q, want main-sub-1", got)
	}
}
