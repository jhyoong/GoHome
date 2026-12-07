package tui

import (
	"fmt"
	"strings"
	"testing"
)

// addChild registers a child session of main with a linked main-timeline entry.
func addChild(m *Model, id, task string, inFlight bool, end string) {
	sv := m.getOrCreateSession(id, 1)
	sv.Task = task
	sv.InFlight = inFlight
	sv.EndReason = end
	m.childToParent[id] = "main"
	main := m.sessions["main"]
	main.Timeline = append(main.Timeline, TimelineEntry{
		Kind: KindTool, ToolName: "subagent", ToolUseID: "tu-" + id,
		ChildSessionID: id, Status: "success",
	})
}

func addWaiting(m *Model, task string) {
	main := m.sessions["main"]
	main.Timeline = append(main.Timeline, TimelineEntry{
		Kind: KindTool, ToolName: "subagent", ToolUseID: "w-" + task,
		Text: `{"task":"` + task + `"}`, Status: "pending",
	})
}

func TestStripHiddenWithoutSubagents(t *testing.T) {
	m := New(nil, "main")
	m.winW, m.winH = 100, 30
	if m.stripHeight() != 0 {
		t.Fatalf("stripHeight = %d, want 0", m.stripHeight())
	}
	if strings.Contains(m.View().Content, "Session:") {
		t.Error("view has a Session: line")
	}
	addChild(m, "c1", "x", true, "")
	if m.stripHeight() != 1 {
		t.Errorf("stripHeight = %d, want 1", m.stripHeight())
	}
}

// TestStripShownForWaitingSubagent checks that the strip shows while the
// first subagent call waits to start, before any child view exists.
func TestStripShownForWaitingSubagent(t *testing.T) {
	m := New(nil, "main")
	m.winW, m.winH = 100, 30
	addWaiting(m, "Write tests")
	if len(m.order) != 1 {
		t.Fatalf("order = %v, want only main", m.order)
	}
	if m.stripHeight() != 1 {
		t.Fatalf("stripHeight = %d, want 1", m.stripHeight())
	}
	if v := m.View().Content; !strings.Contains(v, "Session:") || !strings.Contains(v, "○ Write tests") {
		t.Errorf("view has no strip with the waiting chip:\n%s", v)
	}
	// Once the call ends without starting, the strip goes away again.
	main := m.sessions["main"]
	main.Timeline[len(main.Timeline)-1].Status = "error"
	if m.stripHeight() != 0 {
		t.Errorf("stripHeight = %d after skip, want 0", m.stripHeight())
	}
}

func stripFixture() *Model {
	m := New(nil, "main")
	m.winW, m.winH = 120, 30
	addChild(m, "c1", "Review guard rules", true, "")
	addChild(m, "c2", "Old one", false, "done")
	addChild(m, "c3", "Investigate the auth flow", false, "done")
	addWaiting(m, "Write tests")
	return m
}

func TestStripActiveAndTile(t *testing.T) {
	m := stripFixture()
	got := m.sessionStrip(120)
	want := []string{"Session:", "main", "◐ Review guard rules", "○ Write tests", "Subagent sessions (2)"}
	pos := 0
	for _, w := range want {
		i := strings.Index(got[pos:], w)
		if i < 0 {
			t.Fatalf("missing %q in order in %q", w, got)
		}
		pos += i + len(w)
	}
}

func TestStripFocusedFinishedChild(t *testing.T) {
	m := stripFixture()
	m.setFocus("c3")
	got := m.sessionStrip(120)
	if !strings.Contains(got, "Subagent sessions 2/2: Investigate the auth flow") {
		t.Errorf("got %q", got)
	}
}

func TestStripOverflow(t *testing.T) {
	m := New(nil, "main")
	m.winW = 60
	for i := 0; i < 10; i++ {
		addChild(m, fmt.Sprintf("r%d", i), fmt.Sprintf("running task %d", i), true, "")
	}
	addChild(m, "f1", "finished", false, "done")
	got := m.sessionStrip(60)
	if VisualWidth(got) > 60 {
		t.Errorf("width %d > 60: %q", VisualWidth(got), got)
	}
	i := strings.Index(got, "more")
	if i < 0 || !strings.Contains(got, "Subagent sessions (1)") || i > strings.Index(got, "Subagent") {
		t.Fatalf("want +N more before tile: %q", got)
	}
	shown := strings.Count(got, "◐")
	if !strings.Contains(got, fmt.Sprintf("+%d more", 10-shown)) {
		t.Errorf("wrong N (shown %d): %q", shown, got)
	}
}

func TestStripNarrowCJK(t *testing.T) {
	m := New(nil, "main")
	addChild(m, "a", "日本語のタスクを調べる長いタスク名です", true, "")
	addChild(m, "b", "中文任务描述很长很长很长很长很长", true, "")
	addChild(m, "c", "한국어 작업 설명이 아주 깁니다 정말로", false, "done")
	got := m.sessionStrip(40)
	if VisualWidth(got) > 40 {
		t.Errorf("width %d > 40: %q", VisualWidth(got), got)
	}
}

func TestChipLabel(t *testing.T) {
	if got := chipLabel("first\nsecond"); got != "first" {
		t.Errorf("got %q", got)
	}
	got := chipLabel(strings.Repeat("a", 40))
	if VisualWidth(got) != 24 || !strings.HasSuffix(got, "…") {
		t.Errorf("got %q", got)
	}
}

func TestStripFocusedTileKeepsPosition(t *testing.T) {
	m := stripFixture()
	m.setFocus("c3")
	got := m.sessionStrip(50)
	if !strings.Contains(got, "2/2") {
		t.Errorf("lost position: %q", got)
	}
	if VisualWidth(got) > 50 {
		t.Errorf("width %d: %q", VisualWidth(got), got)
	}
}

func TestStripFocusedRunningChipPinned(t *testing.T) {
	m := New(nil, "main")
	for i := 0; i < 10; i++ {
		addChild(m, fmt.Sprintf("r%d", i), fmt.Sprintf("running task %d", i), true, "")
	}
	m.setFocus("r9")
	got := m.sessionStrip(60)
	if !strings.Contains(got, "◐ running task 9") {
		t.Errorf("focused chip hidden: %q", got)
	}
	if VisualWidth(got) > 60 {
		t.Errorf("width %d: %q", VisualWidth(got), got)
	}
	shown := strings.Count(got, "◐")
	if !strings.Contains(got, fmt.Sprintf("+%d more", 10-shown)) {
		t.Errorf("wrong N (shown %d): %q", shown, got)
	}
}
