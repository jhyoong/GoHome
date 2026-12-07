package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func sendEv(m *Model, sid string, ev agent.Event) {
	ev.SessionID = sid
	m.Update(AgentEventMsg{SessionID: sid, Ev: ev})
}

func TestResumedChildRelinksToNewEntry(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: "tu1", InputJSON: `{"task":"a"}`})
	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "tu1"})
	sendEv(m, "c1", agent.Event{Kind: agent.EventToolCallDone, ToolName: "read", ToolCallID: "r1", InputJSON: `{}`})
	sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "tu1", Content: "done"}})
	if !m.sessions["c1"].Completed {
		t.Fatal("child not completed after the first run")
	}
	before := len(m.sessions["c1"].Timeline)

	sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: "tu2", InputJSON: `{"resume_id":"c1"}`})
	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "tu2"})

	links := subagentLinks(m, "main")
	if links["tu1"] != "c1" || links["tu2"] != "c1" {
		t.Fatalf("links = %v, want both c1", links)
	}
	c := m.sessions["c1"]
	if !c.InFlight || c.Completed {
		t.Errorf("InFlight=%v Completed=%v, want true/false", c.InFlight, c.Completed)
	}
	if len(c.Timeline) != before {
		t.Errorf("timeline len = %d, want %d (kept)", len(c.Timeline), before)
	}

	// The resumed run shows on the new entry; child calls stay in the child.
	sendEv(m, "c1", agent.Event{Kind: agent.EventToolCallDone, ToolName: "read", ToolCallID: "r2", InputJSON: `{"path":"b.go"}`})
	tl := m.sessions["main"].Timeline
	last := len(tl) - 1
	if tl[last].ToolUseID != "tu2" {
		t.Fatalf("child call added to the main timeline: %+v", tl)
	}
	if info := m.subagentInfoFor("main", &tl[last]); info.State != stateRunning || info.Tail[1] != "read b.go" {
		t.Errorf("new entry info = %+v, want running with read b.go last", info)
	}
	if info := m.subagentInfoFor("main", &tl[last-1]); info.State != stateDone || info.Tail != ([2]string{}) {
		t.Errorf("old entry info = %+v, want done without tail", info)
	}
}

func TestLoadResumedSession_LinksAllParentToolUseIDs(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h := []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}}}
	h = append(h, subagentTurn("tu1", "a", "done", false)...)
	h = append(h, subagentTurn("tu2", "a", "done", false)...)
	h = append(h, subagentTurn("tu3", "a", "done", false)...)
	c := resumedChild("p1-sub-1", "tu1", "a")
	c.ParentToolUseIDs = []string{"tu1", "tu2", "tu3"}

	m.LoadResumedSession("p1", h, []*session.Session{c})

	for id, got := range subagentLinks(m, "p1") {
		if got != "p1-sub-1" {
			t.Errorf("entry %s linked to %q", id, got)
		}
	}
}

// TestChat_SubagentLineHasNoSessionID checks that the main view no longer
// shows the child session ID on the subagent line, in any state (ADR-009).
func TestChat_SubagentLineHasNoSessionID(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: "tu1", InputJSON: `{"task":"x"}`})
	sendEv(m, "sub-1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "tu1"})
	if v := subagentViewLine(m); v == "" || strings.Contains(v, "sub-1") {
		t.Errorf("running: session ID shown:\n%s", v)
	}
	sendEv(m, "sub-1", agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"})
	sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "tu1", Content: "r"}})
	if v := subagentViewLine(m); strings.Contains(v, "sub-1") || !strings.Contains(v, "✓ subagent  x  done") {
		t.Errorf("done: session ID shown or line missing:\n%s", v)
	}
}

// subagentViewLine returns the first view line with a subagent line, or "".
func subagentViewLine(m *Model) string {
	for _, l := range strings.Split(StripAnsi(m.View()), "\n") {
		if strings.Contains(l, " subagent  ") {
			return l
		}
	}
	return ""
}
