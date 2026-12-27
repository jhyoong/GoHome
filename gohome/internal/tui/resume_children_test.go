package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func resumedParentHistory() []common.Message {
	h := []common.Message{textMsg(common.RoleUser, "do two things")}
	h = append(h, subagentTurn("tu1", "first", "first done", false)...)
	return append(h, subagentTurn("tu2", "second", "second done", false)...)
}

func resumedModel(h []common.Message, children ...*session.Session) *Model {
	m := New(nil, "p1")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.LoadResumedSession("p1", h, children)
	return m
}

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
	c.History = []common.Message{textMsg(common.RoleUser, task), textMsg(common.RoleAssistant, task+" answer")}
	return c
}

func resumedChildren() []*session.Session {
	return []*session.Session{resumedChild("p1-sub-1", "tu1", "first"), resumedChild("p1-sub-2", "tu2", "second")}
}

func TestLoadResumedSession_ChildIsReadOnly(t *testing.T) {
	m := resumedModel(resumedParentHistory(), resumedChildren()...)

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	before := len(m.sessions["p1-sub-1"].Timeline)
	if m.focused != "p1-sub-1" {
		t.Fatalf("focused = %q, want p1-sub-1", m.focused)
	}
	submit(m, "hello child")

	sv := m.sessions["p1-sub-1"]
	if len(sv.Timeline) != before || sv.ChildRunning {
		t.Errorf("read-only child accepted input: timeline len %d, ChildRunning %v", len(sv.Timeline), sv.ChildRunning)
	}
	select {
	case got := <-m.inputCh:
		t.Errorf("input sent to agent from read-only child: %+v", got)
	default:
	}
}

func subagentTurn(id, task, result string, isErr bool) []common.Message {
	answer := resultMsg(id, result)
	answer.Content[0].IsError = isErr
	return []common.Message{callMsg(id, "subagent", `{"task":"`+task+`"}`), answer}
}

func subagentLinks(m *Model, parentID string) (childIDs []string) {
	for _, e := range m.sessions[parentID].Timeline {
		if isSubagentCall(&e) {
			childIDs = append(childIDs, e.ChildSessionID)
		}
	}
	return childIDs
}

func TestLoadResumedSession_Links(t *testing.T) {
	child := func(n int, callIDs ...string) *session.Session {
		c := resumedChild(fmt.Sprintf("p1-sub-%d", n), "", "same")
		c.ParentToolUseIDs = callIDs
		return c
	}
	call := func(id string) []common.Message { return subagentTurn(id, "same", id+" done", false) }
	denied := subagentTurn("tu1", "same", "denied by user", true)
	denied[1].Content[0].Skip = common.SkipDenied
	again := resumeTurn("tu1", "p1-sub-1", "again", "again done", false)

	for _, c := range []struct {
		name     string
		turns    [][]common.Message
		children []*session.Session
		want     []string
		last     string
	}{
		{"the call decides, not the task", [][]common.Message{call("tu1"), call("tu2"), call("tu3")},
			[]*session.Session{child(1, "tu2"), child(2, "tu1"), child(3, "tu3")}, []string{"p1-sub-2", "p1-sub-1", "p1-sub-3"}, "tu2 done"},
		{"a call without a subagent", [][]common.Message{subagentTurn("tu0", "same", "denied by user", true), call("tu1")},
			[]*session.Session{child(1, "tu1")}, []string{"", "p1-sub-1"}, "tu1 done"},
		{"older calls compacted away", [][]common.Message{call("tu3")},
			[]*session.Session{child(1, "tu1"), child(2, "tu2"), child(3, "tu3")}, []string{"p1-sub-3"}, "same answer"},
		{"a subagent without a call", [][]common.Message{call("tu1")},
			[]*session.Session{child(1, "tu1"), child(2, "")}, []string{"p1-sub-1"}, "tu1 done"},
		{"one subagent, three calls", [][]common.Message{call("tu1"),
			resumeTurn("tu2", "p1-sub-1", "again", "x", false), resumeTurn("tu3", "p1-sub-1", "again", "third done", false)},
			[]*session.Session{child(1, "tu1", "tu2", "tu3")}, []string{"p1-sub-1", "p1-sub-1", "p1-sub-1"}, "third done"},
		{"a repeated call ID", [][]common.Message{call("tu1"), call("tu1"), again},
			[]*session.Session{child(1, "tu1", "tu1"), child(2, "tu1")}, []string{"p1-sub-1", "p1-sub-2", "p1-sub-1"}, "again done"},
		{"a repeated call ID, the first compacted away", [][]common.Message{call("tu1"), again},
			[]*session.Session{child(1, "tu1", "tu1"), child(2, "tu1")}, []string{"p1-sub-2", "p1-sub-1"}, "again done"},
		{"a repeated call ID, the second denied", [][]common.Message{call("tu1"), denied},
			[]*session.Session{child(1, "tu1")}, []string{"p1-sub-1", ""}, "tu1 done"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := resumedModel(slices.Concat(append([][]common.Message{{textMsg(common.RoleUser, "go")}}, c.turns...)...), c.children...)
			if got := subagentLinks(m, "p1"); !slices.Equal(got, c.want) {
				t.Errorf("links = %q, want %q", got, c.want)
			}
			for _, child := range c.children {
				if sv := m.sessions[child.ID]; sv == nil || !sv.Completed || sv.ChildRunning {
					t.Errorf("subagent %s has no read-only view: %+v", child.ID, sv)
				}
			}
			if last := lastEntry(t, m.sessions["p1-sub-1"]); last.Text != c.last {
				t.Errorf("last entry of subagent 1 = %q, want %q", last.Text, c.last)
			}
		})
	}
}

func TestLoadResumedSessionCopiesUsage(t *testing.T) {
	u := common.Usage{InputTokens: 200, OutputTokens: 20}
	child := &session.Session{ID: "p1-sub-1", LastUsage: u, EndReason: "stopped"}
	m := resumedModel(nil, child)
	sv := m.sessions["p1-sub-1"]
	if sv.Usage != u || sv.EndReason != "stopped" {
		t.Fatalf("%+v", sv)
	}
}

func TestLoadResumedChildViewEntries(t *testing.T) {
	h := []common.Message{textMsg(common.RoleUser, "go")}
	h = append(h, subagentTurn("tu1", "first", "first done", false)...)
	h = append(h, resumeTurn("tu2", "p1-sub-1", "again", "resumed failed", true)...)
	child := resumedChild("p1-sub-1", "tu1", "first")
	child.ParentToolUseIDs = []string{"tu1", "tu2"}

	m := resumedModel(h, child)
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
		if e.Kind == KindReturned {
			returned++
		}
	}
	last := tl[len(tl)-1]
	if returned != 1 || last.Kind != KindReturned || last.Text != "resumed failed" || last.Status != "error" {
		t.Errorf("returned entries = %d, last = %+v; want one, from the last call", returned, last)
	}
	if sv.Task != "first" {
		t.Errorf("Task = %q, want first", sv.Task)
	}
}

func modelWithChildView() *Model {
	m := New(nil, "main0")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.getOrCreateSession("main0-sub-1", 1)
	m.setFocus("main0-sub-1")
	return m
}

func requireViews(t *testing.T, m *Model, ids ...string) {
	t.Helper()
	if !slices.Equal(m.order, ids) || len(m.sessions) != len(ids) {
		t.Errorf("views = %v (%d sessions), want only %v", m.order, len(m.sessions), ids)
	}
	if m.focused != ids[0] || m.mainID != ids[0] {
		t.Errorf("focused %q main %q, want %q", m.focused, m.mainID, ids[0])
	}
}

func TestNewDropsOldViews(t *testing.T) {
	m := modelWithChildView()
	m.SetSlashCallbacks(SlashCallbacks{
		NewSession: func() (string, error) { return "main1", nil },
	})
	submit(m, "/new")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	requireViews(t, m, "main1")

	submit(m, "hello")
	if tl := m.mainSession().Timeline; !m.runActive() || len(tl) != 1 || tl[0].Text != "hello" {
		t.Errorf("run active %v, timeline %+v; want hello sent in the new session", m.runActive(), tl)
	}
}

func TestResumeDropsOldViews(t *testing.T) {
	m := modelWithChildView()
	p := resumedParent("p1")
	p.LastUsage = common.Usage{InputTokens: 1200, OutputTokens: 300}
	resumeFromBrowser(m, p, resumedChildren()...)

	requireViews(t, m, "p1", "p1-sub-1", "p1-sub-2")
	if got := subagentLinks(m, "p1"); !slices.Equal(got, []string{"p1-sub-1", "p1-sub-2"}) {
		t.Errorf("links = %q", got)
	}
	if got := m.mainSession().Usage; got != p.LastUsage {
		t.Errorf("Usage = %+v, want %+v", got, p.LastUsage)
	}
	for _, id := range m.order[1:] {
		if sv := m.sessions[id]; sv.Depth != 1 || !sv.Completed || sv.ChildRunning || len(sv.Timeline) != 4 {
			t.Errorf("child %q: Depth=%d Completed=%v ChildRunning=%v, %d entries; want 1/true/false, 4",
				id, sv.Depth, sv.Completed, sv.ChildRunning, len(sv.Timeline))
		}
	}
}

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
	info := m.subagentInfoFor(first)
	if info.Elapsed != 2*time.Minute+10*time.Second {
		t.Fatalf("Elapsed = %v, want 2m10s", info.Elapsed)
	}
	if line := strings.Join(renderSubagentLine(info, 120), "\n"); !strings.Contains(line, "2m10s") {
		t.Errorf("line %q has no 2m10s", line)
	}
}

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

func TestLoadResumedSession_AbandonedParkedChild(t *testing.T) {
	load := func(h []common.Message) *TimelineEntry {
		child := resumedChild("p1-sub-1", "tu1", "first")
		child.EndReason = "parked"
		child.History = append(child.History, callMsg("c1", "shell", `{"command":"make"}`))
		m := resumedModel(h, child)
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
	if e := load(resumedParentHistory()[:2]); e.Status != "pending" {
		t.Errorf("status %q, want pending", e.Status)
	}
}
