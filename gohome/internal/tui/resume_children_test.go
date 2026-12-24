package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// resumedParentHistory is a parent history with two sequential subagent calls.
func resumedParentHistory() []common.Message {
	subagentTurn := func(id, task string) []common.Message {
		return []common.Message{
			{Role: common.RoleAssistant, Content: []common.Block{
				{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "subagent", InputJSON: `{"task":"` + task + `"}`},
			}},
			{Role: common.RoleTool, Content: []common.Block{
				{Kind: common.BlockToolResult, ToolUseID: id, ResultText: task + " done"},
			}},
		}
	}
	h := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "do two things"}}},
	}
	h = append(h, subagentTurn("tu1", "first")...)
	h = append(h, subagentTurn("tu2", "second")...)
	return h
}

// resumedParent is a loaded parent session with resumedParentHistory.
func resumedParent(id string) *session.Session {
	p := session.NewSession(id, "/tmp", "m", "e")
	p.History = resumedParentHistory()
	return p
}

func resumedChild(id, parentToolUseID, task string) *session.Session {
	c := session.NewSession(id, "/tmp", "m", "e")
	c.Depth = 1
	c.ParentID = "p1"
	c.ParentToolUseID = parentToolUseID
	c.ParentToolUseIDs = []string{parentToolUseID}
	c.History = []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: task}}},
		{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockText, Text: task + " answer"}}},
	}
	return c
}

func resumedChildren() []*session.Session {
	return []*session.Session{resumedChild("p1-sub-1", "tu1", "first"), resumedChild("p1-sub-2", "tu2", "second")}
}

// assertResumedChildren checks that both children have read-only views
// linked, in order, to the parent's subagent tool entries.
func assertResumedChildren(t *testing.T, m *Model, parentID string) {
	t.Helper()
	ps := m.sessions[parentID]
	if ps == nil {
		t.Fatalf("no view for parent %q", parentID)
	}
	var linked []string
	for _, e := range ps.Timeline {
		if e.Kind == KindTool && e.ToolName == "subagent" {
			linked = append(linked, e.ChildSessionID)
		}
	}
	if len(linked) != 2 || linked[0] != "p1-sub-1" || linked[1] != "p1-sub-2" {
		t.Fatalf("subagent entries linked to %v, want [p1-sub-1 p1-sub-2]", linked)
	}
	for _, id := range []string{"p1-sub-1", "p1-sub-2"} {
		sv := m.sessions[id]
		if sv == nil {
			t.Fatalf("no view for child %q; order = %v", id, m.order)
		}
		if sv.Depth != 1 || !sv.Completed || sv.InFlight {
			t.Errorf("child %q: Depth=%d Completed=%v InFlight=%v, want 1/true/false", id, sv.Depth, sv.Completed, sv.InFlight)
		}
		// Notice, task, answer, returned.
		if len(sv.Timeline) != 4 {
			t.Errorf("child %q timeline len = %d, want 4", id, len(sv.Timeline))
		}
		if m.childToParent[id] != parentID {
			t.Errorf("childToParent[%q] = %q, want %q", id, m.childToParent[id], parentID)
		}
	}
}

func TestLoadResumedSession_LinksChildren(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	m.LoadResumedSession("p1", resumedParentHistory(), resumedChildren())

	assertResumedChildren(t, m, "p1")
	if m.focused != "p1" {
		t.Errorf("focused = %q, want p1", m.focused)
	}
}

func TestLoadResumedSession_ChildIsReadOnly(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.LoadResumedSession("p1", resumedParentHistory(), resumedChildren())

	// Focus the first child and try to send a message.
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	before := len(m.sessions["p1-sub-1"].Timeline)
	if m.focused != "p1-sub-1" {
		t.Fatalf("focused = %q, want p1-sub-1", m.focused)
	}
	typeRunes(m, "hello child")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	sv := m.sessions["p1-sub-1"]
	if len(sv.Timeline) != before || sv.InFlight {
		t.Errorf("read-only child accepted input: timeline len %d, InFlight %v", len(sv.Timeline), sv.InFlight)
	}
	select {
	case got := <-m.inputCh:
		t.Errorf("input sent to agent from read-only child: %+v", got)
	default:
	}
}

func TestSlashResumeLoadsChildren(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSlashCallbacks(SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "p1", Title: "parent"}}, nil
		},
		ResumeSession: func(l session.Listing) (*session.Session, []*session.Session, error) {
			id := l.ID
			return resumedParent(id), resumedChildren(), nil
		},
	})

	typeRunes(m, "/resume")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter}) // select the only session

	if m.focused != "p1" {
		t.Fatalf("focused = %q, want p1", m.focused)
	}
	assertResumedChildren(t, m, "p1")
}

// subagentTurn is one subagent tool call and its result in a parent history.
func subagentTurn(id, task, result string, isErr bool) []common.Message {
	return []common.Message{
		{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "subagent", InputJSON: `{"task":"` + task + `"}`},
		}},
		{Role: common.RoleTool, Content: []common.Block{
			{Kind: common.BlockToolResult, ToolUseID: id, ResultText: result, IsError: isErr},
		}},
	}
}

// subagentLinks returns ChildSessionID for each subagent entry, keyed by ToolUseID.
func subagentLinks(m *Model, parentID string) map[string]string {
	links := map[string]string{}
	for _, e := range m.sessions[parentID].Timeline {
		if e.Kind == KindTool && e.ToolName == "subagent" {
			links[e.ToolUseID] = e.ChildSessionID
		}
	}
	return links
}

func TestLoadResumedSession_DeniedEntryNotLinked(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}},
	}
	h = append(h, subagentTurn("tu0", "denied task", "denied by user", true)...)
	h = append(h, subagentTurn("tu1", "first", "first done", false)...)
	h = append(h, subagentTurn("tu2", "second", "second done", false)...)

	m.LoadResumedSession("p1", h, resumedChildren())

	got := subagentLinks(m, "p1")
	want := map[string]string{"tu0": "", "tu1": "p1-sub-1", "tu2": "p1-sub-2"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("entry %s linked to %q, want %q (all: %v)", id, got[id], w, got)
		}
	}
}

func TestLoadResumedSession_CompactedParent(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	// Compaction removed the entries for the first two subagent calls.
	h := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "summary of earlier work"}}},
	}
	h = append(h, subagentTurn("tu3", "third", "third done", false)...)
	children := []*session.Session{
		resumedChild("p1-sub-1", "tu1", "first"),
		resumedChild("p1-sub-2", "tu2", "second"),
		resumedChild("p1-sub-3", "tu3", "third"),
	}

	m.LoadResumedSession("p1", h, children)

	if got := subagentLinks(m, "p1")["tu3"]; got != "p1-sub-3" {
		t.Errorf("tu3 linked to %q, want p1-sub-3", got)
	}
	for _, c := range children {
		if sv := m.sessions[c.ID]; sv == nil || !sv.Completed {
			t.Errorf("child %q has no read-only view", c.ID)
		}
	}
}

// TestLoadResumedSession_LinksByToolUseID checks that children whose
// session_start records the parent's tool_use ID link to that entry, even
// when two subagents share the same task text.
func TestLoadResumedSession_LinksByToolUseID(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}},
	}
	h = append(h, subagentTurn("tu1", "same", "done", false)...)
	h = append(h, subagentTurn("tu2", "same", "done", false)...)
	h = append(h, subagentTurn("tu3", "unrelated", "done", false)...)
	a := resumedChild("p1-sub-1", "tu2", "same")
	b := resumedChild("p1-sub-2", "tu1", "same")
	c := resumedChild("p1-sub-3", "tu3", "no match")

	m.LoadResumedSession("p1", h, []*session.Session{a, b, c})

	got := subagentLinks(m, "p1")
	want := map[string]string{"tu1": "p1-sub-2", "tu2": "p1-sub-1", "tu3": "p1-sub-3"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("entry %s linked to %q, want %q (all: %v)", id, got[id], w, got)
		}
	}
}

func TestLoadResumedSession_ChildWithoutEntry(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}},
	}
	h = append(h, subagentTurn("tu1", "first", "first done", false)...)
	children := []*session.Session{
		resumedChild("p1-sub-1", "tu1", "first"),
		resumedChild("p1-sub-2", "", "orphan"),
	}

	m.LoadResumedSession("p1", h, children)

	if got := subagentLinks(m, "p1")["tu1"]; got != "p1-sub-1" {
		t.Errorf("tu1 linked to %q, want p1-sub-1", got)
	}
	sv := m.sessions["p1-sub-2"]
	if sv == nil {
		t.Fatalf("no view for unlinked child p1-sub-2")
	}
	if !sv.Completed || sv.InFlight {
		t.Errorf("unlinked child: Completed=%v InFlight=%v, want true/false", sv.Completed, sv.InFlight)
	}
	if p, ok := m.childToParent["p1-sub-2"]; ok {
		t.Errorf("unlinked child has parent %q, want none", p)
	}
}

func TestLoadResumedSessionCopiesUsage(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	u := common.Usage{InputTokens: 200, OutputTokens: 20}
	child := &session.Session{ID: "p1-sub-1", LastUsage: u, EndReason: "stopped"}
	m.LoadResumedSession("p1", nil, []*session.Session{child})
	sv := m.sessions["p1-sub-1"]
	if sv.Usage != u || sv.EndReason != "stopped" {
		t.Fatalf("%+v", sv)
	}
}

// TestLoadResumedChildViewEntries checks that a loaded child view starts
// with its session ID and ends with what its last call returned.
func TestLoadResumedChildViewEntries(t *testing.T) {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	h := []common.Message{
		{Role: common.RoleUser, Content: []common.Block{{Kind: common.BlockText, Text: "go"}}},
	}
	h = append(h, subagentTurn("tu1", "first", "first done", false)...)
	h = append(h, subagentTurn("tu2", "again", "resumed failed", true)...)
	child := resumedChild("p1-sub-1", "tu1", "first")
	child.ParentToolUseIDs = []string{"tu1", "tu2"}

	m.LoadResumedSession("p1", h, []*session.Session{child})

	sv := m.sessions["p1-sub-1"]
	tl := sv.Timeline
	if e := tl[0]; e.Kind != KindNotice || e.Text != "Subagent session p1-sub-1" {
		t.Errorf("timeline[0] = %s %q, want the session notice", e.Kind, e.Text)
	}
	if e := tl[1]; e.Kind != KindUser || e.Text != "first" {
		t.Errorf("timeline[1] = %s %q, want user %q", e.Kind, e.Text, "first")
	}
	returned := 0
	for _, e := range tl {
		if e.ToolName == "returned" {
			returned++
		}
	}
	last := tl[len(tl)-1]
	if returned != 1 || last.ToolName != "returned" || last.ToolResult != "resumed failed" || last.Status != "error" {
		t.Errorf("returned entries = %d, last = %+v; want one, from the last call", returned, last)
	}
	if sv.Task != "first" {
		t.Errorf("Task = %q, want first", sv.Task)
	}
}

func TestNewDropsChildViews(t *testing.T) {
	m := New(nil, "main0")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.SetSlashCallbacks(SlashCallbacks{
		NewSession: func() (string, error) { return "main1", nil },
	})
	m.getOrCreateSession("main0-sub-1", 1)
	m.childToParent["main0-sub-1"] = "main0"
	m.setFocus("main0-sub-1")

	typeRunes(m, "/new")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	assertOnlyMain(t, m, "main1")
}

func TestResumeDropsOldViews(t *testing.T) {
	m := New(nil, "main0")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.SetSlashCallbacks(SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "p1", Title: "parent"}}, nil
		},
		ResumeSession: func(l session.Listing) (*session.Session, []*session.Session, error) {
			id := l.ID
			return resumedParent(id), resumedChildren(), nil
		},
	})
	m.getOrCreateSession("main0-sub-1", 1)
	m.childToParent["main0-sub-1"] = "main0"
	m.setFocus("main0-sub-1")

	typeRunes(m, "/resume")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if _, ok := m.sessions["main0"]; ok {
		t.Error("old main view kept")
	}
	if _, ok := m.sessions["main0-sub-1"]; ok {
		t.Error("old child view kept")
	}
	if m.focused != "p1" || m.mainID != "p1" {
		t.Errorf("focused %q main %q", m.focused, m.mainID)
	}
	assertResumedChildren(t, m, "p1")
	_ = m.View().Content
}

func assertOnlyMain(t *testing.T, m *Model, id string) {
	t.Helper()
	if len(m.sessions) != 1 || m.sessions[id] == nil {
		t.Errorf("sessions = %v, want only %q", m.sessions, id)
	}
	if len(m.order) != 1 || m.order[0] != id {
		t.Errorf("order = %v", m.order)
	}
	if len(m.childToParent) != 0 {
		t.Errorf("childToParent = %v", m.childToParent)
	}
	if m.focused != id || m.mainID != id {
		t.Errorf("focused %q main %q, want %q", m.focused, m.mainID, id)
	}
	_ = m.View().Content
}

// TestResumedChildLineShowsElapsed checks that a resumed child's subagent
// line shows the time from its first start to its last end.
func TestResumedChildLineShowsElapsed(t *testing.T) {
	m := sizedModel(120, 24)
	children := resumedChildren()
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	children[0].StartedAt = start
	children[0].EndedAt = start.Add(2*time.Minute + 10*time.Second)
	m.LoadResumedSession("p1", resumedParentHistory(), children)

	var first *TimelineEntry
	for i := range m.sessions["p1"].Timeline {
		e := &m.sessions["p1"].Timeline[i]
		if e.ToolUseID == "tu1" {
			first = e
		}
	}
	if first == nil {
		t.Fatal("no tu1 entry")
	}
	info := m.subagentInfoFor("p1", first)
	if info.Elapsed != 2*time.Minute+10*time.Second {
		t.Fatalf("Elapsed = %v, want 2m10s", info.Elapsed)
	}
	if line := strings.Join(renderSubagentLine(info, 120), "\n"); !strings.Contains(line, "2m10s") {
		t.Errorf("line %q has no 2m10s", line)
	}
}

// TestResumedChildEndBeforeStart checks that an end time saved in whole
// seconds, before the exact start, gives no negative elapsed time.
func TestResumedChildEndBeforeStart(t *testing.T) {
	m := New(nil, "")
	children := resumedChildren()
	start := time.Date(2026, 12, 6, 10, 0, 0, 700_000_000, time.UTC)
	children[0].StartedAt = start
	children[0].EndedAt = start.Truncate(time.Second)
	m.LoadResumedSession("p1", resumedParentHistory(), children)
	if sv := m.sessions["p1-sub-1"]; sv.EndedAt.Before(sv.StartedAt) {
		t.Errorf("EndedAt %v before StartedAt %v", sv.EndedAt, sv.StartedAt)
	}
}

// TestSlashResumeRestoresMainUsage checks that /resume shows the loaded
// session's last usage and token total in the main view.
func TestSlashResumeRestoresMainUsage(t *testing.T) {
	m := sizedModel(80, 24)
	usage := common.Usage{InputTokens: 1200, OutputTokens: 300}
	m.SetSlashCallbacks(SlashCallbacks{
		ListSessions: func() ([]session.Listing, error) {
			return []session.Listing{{ID: "p1", Title: "parent"}}, nil
		},
		ResumeSession: func(l session.Listing) (*session.Session, []*session.Session, error) {
			id := l.ID
			p := resumedParent(id)
			p.LastUsage = usage
			return p, nil, nil
		},
	})

	typeRunes(m, "/resume")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	sv := m.sessions["p1"]
	if sv == nil {
		t.Fatal("no p1 view")
	}
	if sv.Usage != usage {
		t.Errorf("Usage = %+v, want %+v", sv.Usage, usage)
	}
}

// The parent went on without its parked subagent, so the open call of the
// subagent will not run: it is not shown as running (follow-up 86).
func TestLoadResumedSession_AbandonedParkedChild(t *testing.T) {
	load := func(h []common.Message) *TimelineEntry {
		m := sizedModel(80, 24)
		child := resumedChild("p1-sub-1", "tu1", "first")
		child.EndReason = "parked"
		child.History = append(child.History, common.Message{Role: common.RoleAssistant, Content: []common.Block{
			{Kind: common.BlockToolUse, ToolUseID: "c1", ToolName: "shell", InputJSON: `{"command":"make"}`},
		}})
		m.LoadResumedSession("p1", h, []*session.Session{child})
		tl := m.sessions["p1-sub-1"].Timeline
		for i := range tl {
			if tl[i].ToolUseID == "c1" {
				return &tl[i]
			}
		}
		t.Fatal("no entry for the open call")
		return nil
	}
	if e := load(resumedParentHistory()); e.Status != "error" || e.ToolResult != abandonedCallMsg {
		t.Errorf("status %q, result %q; want a call that did not run", e.Status, e.ToolResult)
	}
	// While the parent still waits at its subagent call, the call stays open.
	if e := load(resumedParentHistory()[:2]); e.Status != "pending" {
		t.Errorf("status %q, want pending", e.Status)
	}
}
