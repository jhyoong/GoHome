package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/guard"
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
	if strings.HasPrefix(viewText(m), " main") {
		t.Error("view has a line of tabs")
	}
	addChild(m, "c1", "x", true, "")
	if m.stripHeight() != 2 {
		t.Errorf("stripHeight = %d, want 2", m.stripHeight())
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
	if m.stripHeight() != 2 {
		t.Fatalf("stripHeight = %d, want 2", m.stripHeight())
	}
	if v := viewText(m); !strings.HasPrefix(v, " main ") || !strings.Contains(v, "○ Write tests") {
		t.Errorf("view has no waiting tab:\n%s", v)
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

// strip returns the lines of the tabs without colours.
func strip(m *Model, width int) []string {
	return strings.Split(StripAnsi(m.sessionStrip(width)), "\n")
}

// addCall adds a tool call to the view of session id.
func addCall(m *Model, id, tool, input string) {
	m.AddTimelineEntry(id, TimelineEntry{Kind: KindTool, ToolName: tool, Text: input, Status: "pending"})
}

func TestStripOrder(t *testing.T) {
	m := stripFixture()
	got := strip(m, 120)[0]
	pos := 0
	for _, w := range []string{" main", "◐ Review guard rules", "○ Write tests", "✓ 2 done"} {
		i := strings.Index(got[pos:], w)
		if i < 0 {
			t.Fatalf("missing %q in order in %q", w, got)
		}
		pos += i + len(w)
	}
}

func TestStripHeight(t *testing.T) {
	m := New(nil, "main")
	m.winW, m.winH = 100, 30
	check := func(what string, want int) {
		t.Helper()
		if got := m.stripHeight(); got != want {
			t.Errorf("%s: stripHeight = %d, want %d", what, got, want)
		}
		if want > 0 && len(strip(m, m.winW)) != want {
			t.Errorf("%s: %d lines, want %d", what, len(strip(m, m.winW)), want)
		}
	}
	check("no subagents", 0)
	addChild(m, "c1", "x", true, "")
	check("one running", 2)
	m.winW = 59
	check("59 columns", 1)
	m.winW, m.winH = 60, 19
	check("19 rows", 1)
	m.winH = 20
	check("60x20", 2)
	m.sessions["c1"].InFlight, m.sessions["c1"].EndReason = false, "done"
	check("all finished", 1)
}

func TestTabActivity(t *testing.T) {
	m := stripFixture()
	addCall(m, "c1", "shell", `{"command":"git status"}`)
	addCall(m, "c1", "read", `{"path":"gohome/internal/guard/guard.go"}`)
	s := strip(m, 120)
	for label, want := range map[string]string{"Review guard rules": "read guard.go", "Write tests": "waiting"} {
		i := strings.Index(s[1], want)
		if i < 0 || VisualWidth(s[1][:i]) != VisualWidth(s[0][:strings.Index(s[0], label)]) {
			t.Errorf("%q is not below %q:\n%s", want, label, strings.Join(s, "\n"))
		}
	}
	if !strings.HasPrefix(s[1], "━━━━━━ ") {
		t.Errorf("the open tab is not underlined: %q", s[1])
	}
}

func TestTabNeedsYou(t *testing.T) {
	m := sizedModel(120, 30)
	addChild(m, "c1", "Review guard", true, "")
	addChild(m, "c2", "Write tests", true, "")
	sendReq(m, guard.ApprovalRequest{SessionID: "c1", Tool: "shell", Input: jsonInput("command", "ls")})
	sendQuestion(m, "c2", qDatabase)
	s := strip(m, 120)
	for _, want := range []string{" !  Review guard", " !  Write tests"} {
		if !strings.Contains(s[0], want) {
			t.Errorf("no %q in %q", want, s[0])
		}
	}
	if !strings.Contains(s[1], "needs approval") || !strings.Contains(s[1], "has a question") {
		t.Errorf("second line = %q", s[1])
	}
	// The open view shows its own prompt: no mark. A prompt of the open view
	// that waits behind another one is marked.
	m.setFocus("c1")
	if s = strip(m, 120); strings.Contains(s[0], "!  Review guard") || !strings.Contains(s[0], "!  Write tests") {
		t.Errorf("c1 open: %q", s[0])
	}
	m.setFocus("c2")
	if s = strip(m, 120); !strings.Contains(s[0], "!  Review guard") || !strings.Contains(s[0], "!  Write tests") {
		t.Errorf("c2 open: %q", s[0])
	}
}

func TestTabMainNeedsYou(t *testing.T) {
	m := sizedModel(120, 30)
	addChild(m, "c1", "Review guard", true, "")
	m.setFocus("c1")
	sendShellReq(m, "ls", "", false)
	if s := strip(m, 120); !strings.HasPrefix(s[0], " !  main") || !strings.Contains(s[1], "needs approval") {
		t.Errorf("main is not marked:\n%s", strings.Join(s, "\n"))
	}
	if rowWith(plainFrame(m), "Allow this shell command?", " main ━━") == "" {
		t.Errorf("the prompt does not name main:\n%s", plainFrame(m))
	}
}

func TestTabParked(t *testing.T) {
	m := sizedModel(120, 30)
	addChild(m, "c1", "Remove old files", false, "parked")
	if s := strip(m, 120); len(s) != 2 || !strings.Contains(s[0], "○ Remove old files") || !strings.Contains(s[1], "waiting for you") {
		t.Errorf("parked subagent:\n%s", strings.Join(s, "\n"))
	}
}

func manyRunning(n int) *Model {
	m := sizedModel(80, 30)
	for i := range n {
		addChild(m, fmt.Sprintf("r%d", i), fmt.Sprintf("running task %d", i), true, "")
	}
	return m
}

// requireMore checks that +N more counts the tabs that are not shown.
func requireMore(t *testing.T, line string, total int) {
	t.Helper()
	shown := strings.Count(line, "running")
	if !strings.Contains(line, fmt.Sprintf("+%d more", total-shown)) {
		t.Errorf("wrong count (%d of %d shown): %q", shown, total, line)
	}
}

func TestTabNeedsYouNeverFolded(t *testing.T) {
	m := manyRunning(8)
	sendReq(m, guard.ApprovalRequest{SessionID: "r7", Tool: "shell", Input: jsonInput("command", "ls")})
	s := strip(m, 80)
	if !strings.Contains(s[0], " !  running") || !strings.Contains(s[1], "needs approval") {
		t.Errorf("the tab that waits is folded:\n%s", strings.Join(s, "\n"))
	}
	requireMore(t, s[0], 8)
}

func TestTabOpenNeverFolded(t *testing.T) {
	for _, h := range []int{30, 15} {
		m := manyRunning(10)
		m.winH = h
		m.setFocus("r9")
		s := strip(m, 80)
		if len(s) == 2 && !strings.Contains(s[1], "━━━━") {
			t.Errorf("the open tab is folded:\n%s", strings.Join(s, "\n"))
		}
		if len(s) == 1 && !strings.Contains(m.sessionStrip(80), bandSeq()) {
			t.Errorf("the open tab is folded: %q", s[0])
		}
		requireMore(t, s[0], 10)
	}
}

// When even the tabs that wait do not fit, the fold says that one waits.
func TestTabAllNeedYou(t *testing.T) {
	m := manyRunning(8)
	for i := range 8 {
		sendReq(m, guard.ApprovalRequest{SessionID: fmt.Sprintf("r%d", i), Tool: "shell", Input: jsonInput("command", "ls")})
	}
	s := strip(m, 80)
	if !strings.Contains(s[0], " !  +") {
		t.Errorf("the fold is not marked:\n%s", strings.Join(s, "\n"))
	}
}

func TestTabFinished(t *testing.T) {
	m := sizedModel(100, 30)
	addChild(m, "a", "First task", false, "done")
	addChild(m, "b", "Second task", false, "stopped")
	if s := strip(m, 100); len(s) != 1 || !strings.Contains(s[0], "✓ 2 done") {
		t.Errorf("got %q", s)
	}
	addChild(m, "c", "Third task", false, "error")
	if s := strip(m, 100); !strings.Contains(s[0], "✗ 2 done, 1 failed") {
		t.Errorf("got %q", s)
	}
	m.setFocus("b")
	if s := strip(m, 100); !strings.Contains(s[0], "2 of 3: Second task") {
		t.Errorf("got %q", s)
	}
	m = sizedModel(100, 30)
	addChild(m, "c", "Third task", false, "error")
	if s := strip(m, 100); !strings.Contains(s[0], "✗ 1 failed") || strings.Contains(s[0], "done") {
		t.Errorf("got %q", s)
	}
}

func TestTabWidths(t *testing.T) {
	m := sizedModel(80, 30)
	addChild(m, "a", "日本語のタスクを調べる長いタスク名です", true, "")
	addChild(m, "b", "中文任务描述很长很长很长很长很长", true, "")
	addChild(m, "c", "한국어 작업 설명이 아주 깁니다 정말로", false, "done")
	addChild(m, "d", "👨‍👩‍👧 family task with\x1b[31m colour\nand lines", true, "")
	addWaiting(m, "Write a very long set of tests for the parser")
	addCall(m, "a", "shell", `{"command":"go test ./...\n\techo 数据库数据库数据库"}`)
	sendReq(m, guard.ApprovalRequest{SessionID: "b", Tool: "shell", Input: jsonInput("command", "ls")})
	for _, focus := range []string{"main", "a", "c"} {
		m.setFocus(focus)
		for w := 20; w <= 200; w++ {
			for _, h := range []int{12, 30} {
				m.winW, m.winH = w, h
				s := strip(m, w)
				if len(s) != m.stripHeight() {
					t.Fatalf("%s %dx%d: %d lines, stripHeight %d", focus, w, h, len(s), m.stripHeight())
				}
				for _, l := range s {
					if VisualWidth(l) > w {
						t.Fatalf("%s %dx%d: %d columns: %q", focus, w, h, VisualWidth(l), l)
					}
				}
			}
		}
	}
	assertNoRawControls(t, m.sessionStrip(200))
}

func TestNotificationLine(t *testing.T) {
	m := sizedModel(100, 30)
	addChild(m, "c1", "Review guard", true, "")
	m.contextNotice = "Context is 82% full"
	if got := m.notificationLine(); got != "Context is 82% full" {
		t.Errorf("a child runs: %q, want the context warning", got)
	}
	sendShellReq(m, "one", "", false)
	sendShellReq(m, "two", "", false)
	if got := m.notificationLine(); got != "Context is 82% full" {
		t.Errorf("two prompts: %q, want the context warning", got)
	}
}

// The options and the key line of a prompt are in view, whatever else is.
func TestFrameFits(t *testing.T) {
	for _, h := range []int{12, 16, 20, 24} {
		for _, w := range []int{44, 80, 120} {
			m := sizedModel(w, h)
			for i := range 3 {
				addChild(m, fmt.Sprintf("c%d", i), "Review the guard whitelist", true, "")
			}
			for range 40 {
				m.AddTimelineEntry("main", TimelineEntry{Kind: KindNotice, Text: "line"})
			}
			m.pendingMessages = []string{"one", "two"}
			m.statusMsg = "a status"
			m.contextNotice = "Context is 82% full"
			sendReq(m, guard.ApprovalRequest{SessionID: "c1", Tool: "write",
				Input: toolInput(t, map[string]any{"path": "/nowhere/a.txt", "content": contentLines(30)})})
			out := plainFrame(m)
			lines := strings.Split(out, "\n")
			if len(lines) > h {
				t.Errorf("%dx%d: %d lines", w, h, len(lines))
			}
			for _, l := range lines {
				if VisualWidth(l) > w {
					t.Errorf("%dx%d: line too wide: %q", w, h, l)
				}
			}
			for _, want := range []string{"/nowhere/a.txt  new file · 30 lines", " › 1  ", "try another way", "Esc deny and stop"} {
				if rowWith(out, want) == "" {
					t.Errorf("%dx%d: %q is not in view:\n%s", w, h, want, out)
				}
			}
		}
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

// A subagent whose task is not known is not shown with its session ID.
func TestTabWithoutTask(t *testing.T) {
	m := sizedModel(100, 30)
	addChild(m, "k7q2mxda-sub-1", "", true, "")
	sendReq(m, guard.ApprovalRequest{SessionID: "k7q2mxda-sub-1", Tool: "shell", Input: jsonInput("command", "ls")})
	if s := m.sessionStrip(100); strings.Contains(s, "k7q2mxda") || !strings.Contains(s, "a subagent") {
		t.Errorf("tabs = %q", StripAnsi(s))
	}
	if row := rowWith(plainFrame(m), "Allow this shell command?"); !strings.Contains(row, "◐ a subagent") {
		t.Errorf("title line = %q", row)
	}
}
