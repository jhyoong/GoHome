package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func sendEv(m *Model, sid string, ev agent.Event) {
	ev.SessionID = sid
	m.Update(AgentEventMsg{SessionID: sid, Ev: ev})
}

func TestResumedChildRelinksToNewEntry(t *testing.T) {
	m := sizedModel(80, 24)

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
	if !c.ChildRunning || c.Completed {
		t.Errorf("ChildRunning=%v Completed=%v, want true/false", c.ChildRunning, c.Completed)
	}
	if len(c.Timeline) != before {
		t.Errorf("timeline len = %d, want %d (kept)", len(c.Timeline), before)
	}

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
	h = append(h, resumeTurn("tu2", "p1-sub-1", "a", "done", false)...)
	h = append(h, resumeTurn("tu3", "p1-sub-1", "a", "done", false)...)
	c := resumedChild("p1-sub-1", "tu1", "a")
	c.ParentToolUseIDs = []string{"tu1", "tu2", "tu3"}

	m.LoadResumedSession("p1", h, []*session.Session{c})

	for id, got := range subagentLinks(m, "p1") {
		if got != "p1-sub-1" {
			t.Errorf("entry %s linked to %q", id, got)
		}
	}
}

func TestChat_SubagentLineHasNoSessionID(t *testing.T) {
	m := sizedModel(80, 24)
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

func subagentViewLine(m *Model) string {
	for _, l := range strings.Split(StripAnsi(m.View().Content), "\n") {
		if strings.Contains(l, " subagent  ") {
			return l
		}
	}
	return ""
}

func TestParkedChildCarriesOn(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	child := resumedChild("p1-sub-1", "s1", "first")
	child.EndReason = "parked"
	child.History[1].Content = []common.Block{{Kind: common.BlockToolUse, ToolUseID: "c1", ToolName: "read", InputJSON: `{"path":"a.go"}`}}
	m.LoadResumedSession("p1", []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}},
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockToolUse, ToolUseID: "s1", ToolName: "subagent", InputJSON: `{"task":"first"}`},
			{Kind: common.BlockToolUse, ToolUseID: "s2", ToolName: "subagent", InputJSON: `{"task":"second"}`},
		}},
	}, []*session.Session{child})

	parent, c := m.sessions["p1"], m.sessions["p1-sub-1"]
	entry := func(sv *SessionView, id string) *TimelineEntry {
		t.Helper()
		var found *TimelineEntry
		for i := range sv.Timeline {
			if sv.Timeline[i].ToolUseID == id {
				if found != nil {
					t.Fatalf("two entries for call %s", id)
				}
				found = &sv.Timeline[i]
			}
		}
		if found == nil {
			t.Fatalf("no entry for call %s", id)
		}
		return found
	}
	checkStates := func(when string, s1, s2 subagentState) {
		t.Helper()
		if got, _ := m.subagentStateOf("p1", entry(parent, "s1")); got != s1 {
			t.Errorf("%s: s1 is %q, want %q", when, got, s1)
		}
		if got, _ := m.subagentStateOf("p1", entry(parent, "s2")); got != s2 {
			t.Errorf("%s: s2 is %q, want %q", when, got, s2)
		}
	}
	checkStates("loaded", stateParked, stateWaiting)
	if got := entry(c, "c1").Status; got != "pending" {
		t.Errorf("parked call status = %q, want pending", got)
	}
	nParent, nChild := len(parent.Timeline), len(c.Timeline)

	sendEv(m, "p1-sub-1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "p1", ToolCallID: "s1"})
	checkStates("carried on", stateRunning, stateWaiting)
	if !c.ChildRunning || c.Completed || c.EndReason != "" {
		t.Errorf("child ChildRunning=%v Completed=%v EndReason=%q, want true/false/empty", c.ChildRunning, c.Completed, c.EndReason)
	}
	if entry(parent, "s2").ChildSessionID != "" {
		t.Error("the child was also linked to s2")
	}

	sendEv(m, "p1-sub-1", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "c1", Content: "file text"}})
	if e := entry(c, "c1"); e.ToolResult != "file text" || e.Status != "success" {
		t.Errorf("c1 entry = %+v, want the result", e)
	}
	tasks := 0
	for _, e := range c.Timeline {
		if e.Kind == KindUser && e.Text == "first" {
			tasks++
		}
	}
	if tasks != 1 || c.Task != "first" {
		t.Errorf("the task shows %d times, Task = %q; want once, first", tasks, c.Task)
	}
	if len(c.Timeline) != nChild {
		t.Errorf("child timeline has %d entries, want %d", len(c.Timeline), nChild)
	}

	sendEv(m, "p1-sub-1", agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"})
	sendEv(m, "p1", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "s1", Content: "answer"}})
	checkStates("ended", stateDone, stateWaiting)
	if e := entry(parent, "s1"); e.ToolResult != "answer" || e.Status != "success" {
		t.Errorf("s1 entry = %+v, want the result", e)
	}
	if len(parent.Timeline) != nParent {
		t.Errorf("parent timeline has %d entries, want %d", len(parent.Timeline), nParent)
	}
}

func TestResumedChildRepeatedToolUseID(t *testing.T) {
	m := sizedModel(80, 24)
	call := func(input string) {
		sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: "call_0", InputJSON: input})
		sendEv(m, "c1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "call_0"})
	}
	call(`{"task":"first"}`)
	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"})
	sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "call_0", Content: "done"}})
	call(`{"task":"second","resume_id":"c1"}`)

	tl := m.sessions["main"].Timeline
	if e := tl[len(tl)-1]; e.ToolUseID != "call_0" || e.hasResult || e.ChildSessionID != "c1" {
		t.Errorf("second call entry = %+v, want it linked to c1", e)
	}
	c := m.sessions["c1"]
	if last := c.Timeline[len(c.Timeline)-1]; last.Kind != KindUser || last.Text != "second" || c.Task != "second" {
		t.Errorf("last child entry = %s %q, Task = %q, want the task second", last.Kind, last.Text, c.Task)
	}
}

func resumeTurn(id, childID, task, result string, isErr bool) []common.Message {
	turn := subagentTurn(id, task, result, isErr)
	turn[0].Content[0].InputJSON = `{"task":"` + task + `","resume_id":"` + childID + `"}`
	return turn
}

func TestLoadResumedSession_RepeatedCallIDs(t *testing.T) {
	const x = "call_0"
	c1, c2 := resumedChild("p1-sub-1", x, "a"), resumedChild("p1-sub-2", x, "b")
	c1.ParentToolUseIDs = []string{x, x}
	whole := []common.Message{{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}}}
	whole = append(whole, subagentTurn(x, "a", "a done", false)...)
	whole = append(whole, subagentTurn(x, "b", "b done", false)...)
	whole = append(whole, resumeTurn(x, "p1-sub-1", "again", "again done", false)...)
	compacted := append(whole[:1:1], whole[3:]...)

	for name, c := range map[string]struct {
		history []common.Message
		want    []string
	}{
		"whole":                    {whole, []string{"p1-sub-1", "p1-sub-2", "p1-sub-1"}},
		"first call was compacted": {compacted, []string{"p1-sub-2", "p1-sub-1"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := New(nil, "p1")
			m.LoadResumedSession("p1", c.history, []*session.Session{c1, c2})
			var got []string
			for _, e := range m.sessions["p1"].Timeline {
				if e.ToolName == "subagent" {
					got = append(got, e.ChildSessionID)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("links = %v, want %v", got, c.want)
			}
			if last := lastEntry(t, m.sessions["p1-sub-1"]); last.ToolResult != "again done" {
				t.Errorf("last entry of subagent 1 = %+v, want its second result", last)
			}
		})
	}
}
