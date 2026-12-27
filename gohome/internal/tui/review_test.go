package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func TestScrollStaysWhenTheWindowGetsTallerAndNarrower(t *testing.T) {
	m := sizedModel(100, 26)
	for i := range 80 {
		m.AddTimelineEntry("main", TimelineEntry{Kind: KindAssistant, Text: fmt.Sprintf("m%d", i) + strings.Repeat(" more words", 25)})
	}
	m.View()
	m.scrollBy(-5)
	m.View()
	before := m.chat.ScrollState()
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 60})
	m.View()
	if after := m.chat.ScrollState(); after.Entry != before.Entry {
		t.Errorf("first entry on the screen = %d, want %d", after.Entry, before.Entry)
	}
}

func TestLoadResumedSession_DeniedCallTakesNoLink(t *testing.T) {
	call := func(id, task string) common.Message {
		return common.Message{Role: common.RoleAssistant, Content: []common.Block{{Kind: common.BlockToolUse, ToolUseID: id, ToolName: "subagent", InputJSON: `{"task":"` + task + `"}`}}}
	}
	result := func(id string, skip common.SkipKind) common.Message {
		return common.Message{Role: common.RoleTool, Content: []common.Block{{Kind: common.BlockToolResult, ToolUseID: id, ResultText: "x", Skip: skip, IsError: skip != ""}}}
	}
	child := session.NewSession("p1-sub-1", "", "", "")
	child.ParentToolUseIDs = []string{"call_0"}
	m := New(nil, "p1")
	m.LoadResumedSession("p1", []common.Message{call("call_0", "a"), result("call_0", ""), call("call_0", "b"), result("call_0", common.SkipDenied)}, []*session.Session{child})
	var got []string
	for _, e := range m.sessions["p1"].Timeline {
		if e.ToolName == "subagent" {
			got = append(got, e.ChildSessionID)
		}
	}
	if len(got) != 2 || got[0] != "p1-sub-1" || got[1] != "" {
		t.Errorf("links = %q, want only the call that ran", got)
	}
}

func TestDiffUsesTheFolderInWhichTheEditStarts(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "x.txt"), []byte("one\ntwo\nold\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := sizedModel(100, 40)
	ev := agent.Event{Kind: agent.EventToolCallDone, ToolCallID: "e1", ToolName: "edit", InputJSON: `{"path":"x.txt","old_string":"old","new_string":"new"}`, Dir: root}
	sendEv(m, "main", ev)
	ev.Kind, ev.Dir = agent.EventToolStarted, sub
	sendEv(m, "main", ev)
	if got := m.sessions["main"].Timeline[0].DiffPreview; !strings.Contains(got, "3  - old") {
		t.Errorf("diff = %q, want the line number of the file in the new folder", got)
	}
}
