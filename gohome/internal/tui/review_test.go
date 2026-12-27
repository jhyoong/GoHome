package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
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
