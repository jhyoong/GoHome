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
	m.Update(agentEventMsg{SessionID: sid, Ev: ev})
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

	// Shadow entries of the resumed run land after the new entry.
	sendEv(m, "c1", agent.Event{Kind: agent.EventToolCallDone, ToolName: "read", ToolCallID: "r2", InputJSON: `{}`})
	tl := m.sessions["main"].Timeline
	last := len(tl) - 1
	if !tl[last].Shadow || tl[last].ToolUseID != "r2" || tl[last-1].ToolUseID != "tu2" {
		t.Errorf("shadow not placed after the new entry: %+v", tl)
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

func TestChat_SubagentIDHint(t *testing.T) {
	for _, st := range []string{"pending", "success", "error"} {
		e := TimelineEntry{Kind: KindTool, ToolName: "subagent", Text: `{"task":"x"}`, Status: st, ChildSessionID: "sub-1"}
		if st != "pending" {
			e.ToolResult = "r"
		}
		if !strings.Contains(strings.Join(stripAll(renderOne(e, 80)), "\n"), "subagent sub-1") {
			t.Errorf("%s: no id hint", st)
		}
	}
}
