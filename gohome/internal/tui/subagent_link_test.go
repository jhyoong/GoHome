package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// startThreeSubagentCalls submits a message on the main session and adds
// three pending subagent tool entries t1, t2, t3 from one assistant message.
func startThreeSubagentCalls(t *testing.T) *Model {
	t.Helper()
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	typeRunes(m, "go")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, id := range []string{"t1", "t2", "t3"} {
		m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
			Kind: agent.EventToolCallDone, SessionID: "main",
			ToolName: "subagent", ToolCallID: id, InputJSON: `{"task":"` + id + `"}`,
		}})
	}
	return m
}

// startChild sends EventSessionStarted for childID, linked to toolUseID.
func startChild(m *Model, childID, toolUseID string) {
	m.Update(AgentEventMsg{SessionID: childID, Ev: agent.Event{
		Kind: agent.EventSessionStarted, SessionID: childID,
		ParentSessionID: "main", ToolCallID: toolUseID,
	}})
}

// childOf returns the ChildSessionID of the main tool entry toolUseID.
func childOf(t *testing.T, m *Model, toolUseID string) string {
	t.Helper()
	for _, e := range m.sessions["main"].Timeline {
		if e.Kind == KindTool && e.ToolUseID == toolUseID {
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

// TestSubagentTailUnderOwnEntry checks that a child's tool calls show in
// the tail of its own subagent entry only, and add no main timeline entries.
func TestSubagentTailUnderOwnEntry(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")
	before := len(m.sessions["main"].Timeline)
	m.Update(AgentEventMsg{SessionID: "main-sub-1", Ev: agent.Event{
		Kind: agent.EventToolCallDone, SessionID: "main-sub-1",
		ToolName: "read", ToolCallID: "c1", InputJSON: `{"path":"a"}`,
	}})
	tl := m.sessions["main"].Timeline
	if len(tl) != before {
		t.Fatalf("main timeline grew from %d to %d", before, len(tl))
	}
	for i := range tl {
		e := &tl[i]
		if e.ToolName != "subagent" {
			continue
		}
		tail := m.subagentInfoFor("main", e).Tail
		if want := e.ToolUseID == "t1"; (tail[0] == "read a") != want {
			t.Errorf("%s tail = %q", e.ToolUseID, tail)
		}
	}
}

func TestChildViewStartsWithTask(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")
	sv := m.sessions["main-sub-1"]
	if len(sv.Timeline) != 2 {
		t.Fatalf("child timeline len = %d, want 2", len(sv.Timeline))
	}
	if e := sv.Timeline[0]; e.Kind != KindNotice || e.Text != "Subagent session main-sub-1" {
		t.Errorf("timeline[0] = %s %q, want notice %q", e.Kind, e.Text, "Subagent session main-sub-1")
	}
	if e := sv.Timeline[1]; e.Kind != KindUser || e.Text != "t1" {
		t.Errorf("timeline[1] = %s %q, want user %q", e.Kind, e.Text, "t1")
	}
	if sv.Task != "t1" {
		t.Errorf("Task = %q, want t1", sv.Task)
	}
}

// TestChildViewTaskSanitized checks that control sequences in the task do
// not reach the child view.
func TestChildViewTaskSanitized(t *testing.T) {
	m := startThreeSubagentCalls(t)
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventToolCallDone, SessionID: "main",
		ToolName: "subagent", ToolCallID: "t4", InputJSON: `{"task":"a\u001b[31mred"}`,
	}})
	startChild(m, "main-sub-4", "t4")
	sv := m.sessions["main-sub-4"]
	if got := sv.Timeline[1].Text; strings.ContainsRune(got, 0x1b) || sv.Task != got {
		t.Errorf("task text = %q, Task = %q; want no escape, both equal", got, sv.Task)
	}
}

// TestChildViewLiveResumeAddsTask checks that resuming an existing child
// (resume_id) appends only the new task.
func TestChildViewLiveResumeAddsTask(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventToolCallDone, SessionID: "main",
		ToolName: "subagent", ToolCallID: "t4", InputJSON: `{"task":"more","resume_id":"main-sub-1"}`,
	}})
	startChild(m, "main-sub-1", "t4")
	tl := m.sessions["main-sub-1"].Timeline
	if len(tl) != 3 {
		t.Fatalf("child timeline len = %d, want 3", len(tl))
	}
	if e := tl[2]; e.Kind != KindUser || e.Text != "more" {
		t.Errorf("timeline[2] = %s %q, want user %q", e.Kind, e.Text, "more")
	}
}

func TestReturnedEntryAppended(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventToolResult, SessionID: "main",
		Result: &agent.ToolResult{ToolUseID: "t1", Content: "final answer"},
	}})
	tl := m.sessions["main-sub-1"].Timeline
	last := tl[len(tl)-1]
	if last.Kind != KindTool || last.ToolName != "returned" || last.ToolResult != "final answer" || last.Status != "success" {
		t.Errorf("last child entry = %+v, want returned tool entry with the result", last)
	}

	startChild(m, "main-sub-2", "t2")
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventToolResult, SessionID: "main",
		Result: &agent.ToolResult{ToolUseID: "t2", Content: "failed", IsError: true},
	}})
	tl = m.sessions["main-sub-2"].Timeline
	if last := tl[len(tl)-1]; last.ToolName != "returned" || last.Status != "error" {
		t.Errorf("last child entry = %+v, want returned with error status", last)
	}
}
