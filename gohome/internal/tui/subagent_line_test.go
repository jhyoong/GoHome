package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestRenderSubagentLine(t *testing.T) {
	cases := []struct {
		name string
		info subagentInfo
		want []string
	}{
		{"done", subagentInfo{State: stateDone, Task: "Investigate the auth flow", Tools: 14, Elapsed: 130 * time.Second,
			CtxPct: 31, CtxTokens: 40000, TPS: 42.4},
			[]string{"✓ subagent  Investigate the auth flow  done · 14 tools · 2m10s · ctx 40.0k (31%) · 42 tok/s"}},
		{"running", subagentInfo{State: stateRunning, Task: "Review guard whitelist rules", Tools: 5, Elapsed: 38 * time.Second,
			CtxPct: 12, CtxTokens: 15000, TPS: 41.6,
			Tail: [2]string{"shell go test ./gohome/internal/guard/", "read gohome/internal/guard/guard.go"}},
			[]string{
				"◐ subagent  Review guard whitelist rules  running · 5 tools · 38.0s · ctx 15.0k (12%) · 42 tok/s",
				"    │ shell go test ./gohome/internal/guard/",
				"    └ read gohome/internal/guard/guard.go",
			}},
		{"running one tool", subagentInfo{State: stateRunning, Task: "t", Tools: 1, Tail: [2]string{"read a.go", ""}},
			[]string{"◐ subagent  t  running · 1 tool", "    └ read a.go"}},
		{"waiting", subagentInfo{State: stateWaiting, Task: "Write tests for the new parser"},
			[]string{"○ subagent  Write tests for the new parser  waiting"}},
		{"failed", subagentInfo{State: stateFailed, Reason: "context limit reached", Task: "Fix the parser", Tools: 5,
			Elapsed: 38 * time.Second, CtxPct: 12, CtxTokens: 15000},
			[]string{"✗ subagent  Fix the parser  failed · 5 tools · 38.0s · ctx 15.0k (12%) · context limit reached"}},
		{"stopped", subagentInfo{State: stateStopped, Task: "Refactor the config loader", Tools: 3, Elapsed: 20 * time.Second,
			CtxPct: 8, CtxTokens: 10000},
			[]string{"■ subagent  Refactor the config loader  stopped · 3 tools · 20.0s · ctx 10.0k (8%) · you denied a call"}},
		{"cancelled unknown elapsed", subagentInfo{State: stateCancelled, Task: "Look around", Tools: 2},
			[]string{"■ subagent  Look around  cancelled · 2 tools"}},
		{"parked", subagentInfo{State: stateParked, Task: "Refactor the config loader", Tools: 3, Elapsed: 20 * time.Second},
			[]string{"○ subagent  Refactor the config loader  parked · 3 tools · 20.0s · waiting for your approval"}},
		{"skipped", subagentInfo{State: stateSkipped, Reason: "steered before it started", Task: "Update the README"},
			[]string{"– subagent  Update the README  skipped · steered before it started"}},
		{"skipped no reason", subagentInfo{State: stateSkipped, Task: "Update the README"},
			[]string{"– subagent  Update the README  skipped"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := stripAll(renderSubagentLine(tc.info, 120))
			if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestRenderSubagentLineNarrow(t *testing.T) {
	info := subagentInfo{State: stateRunning, Task: "Investigate the auth flow", Tools: 5, Elapsed: 38 * time.Second,
		CtxPct: 12, CtxTokens: 15000, TPS: 42,
		Tail: [2]string{"shell go test ./gohome/internal/guard/ -run TestSomethingLong", "read gohome/internal/guard/guard.go"}}

	// At 90 columns the task is cut and every stat stays.
	full := "running · 5 tools · 38.0s · ctx 15.0k (12%) · 42 tok/s"
	line := StripAnsi(renderSubagentLine(info, 90)[0])
	if !strings.HasSuffix(line, "  "+full) || strings.Contains(line, "Investigate the auth flow") {
		t.Errorf("width 90: stats dropped or task not cut: %q", line)
	}

	// At 75 columns the task is at its minimum, so tok/s goes.
	line = StripAnsi(renderSubagentLine(info, 75)[0])
	if strings.Contains(line, "tok/s") || !strings.HasSuffix(line, "ctx 15.0k (12%)") {
		t.Errorf("width 75: tok/s kept or ctx tokens dropped: %q", line)
	}

	// At 65 columns the ctx token count goes; the percent stays.
	line = StripAnsi(renderSubagentLine(info, 65)[0])
	if !strings.HasSuffix(line, "38.0s · ctx 12%") {
		t.Errorf("width 65: want ctx percent only: %q", line)
	}

	// At 60 columns ctx goes too; the base stats stay.
	line = StripAnsi(renderSubagentLine(info, 60)[0])
	if strings.Contains(line, "ctx") || !strings.Contains(line, "running · 5 tools · 38.0s") {
		t.Errorf("width 60: ctx kept or base stats missing: %q", line)
	}

	// A long task on a wide screen is cut; the stats stay whole.
	long := info
	long.Task = "Read-only code audit (DO NOT edit any file). Scope: agent event pipeline, retry, token accounting and persistence on branch feat/ui-ux-refresh in this Go repo."
	line = StripAnsi(renderSubagentLine(long, 160)[0])
	if !strings.HasSuffix(line, "…  "+full) || VisualWidth(line) != 160 {
		t.Errorf("width 160 long task: %q", line)
	}

	// A cut never leaves a dangling separator.
	for w := 5; w <= 100; w++ {
		if l := StripAnsi(renderSubagentLine(info, w)[0]); strings.HasSuffix(strings.TrimRight(l, " "), "·") {
			t.Errorf("width %d: line ends with a separator: %q", w, l)
		}
	}

	info.Task = "调查认证流程中的错误处理问题并修复它"
	for _, w := range []int{40, 30, 12, 5} {
		for i, l := range renderSubagentLine(info, w) {
			if got := VisualWidth(l); got > w {
				t.Errorf("width %d line %d: %d columns: %q", w, i, got, StripAnsi(l))
			}
		}
	}
}

func TestSubagentTaskSanitized(t *testing.T) {
	m := New(nil, "main")
	m.sessions["main"].Timeline = []TimelineEntry{{Kind: KindTool, ToolName: "subagent", Status: "pending",
		Text: `{"task":"fix\u001b[31m parser\nsecond line\tx"}`}}
	info := m.subagentInfoFor("main", &m.sessions["main"].Timeline[0])
	if info.Task != "fix parser" {
		t.Errorf("Task = %q, want %q", info.Task, "fix parser")
	}
	line := strings.Join(renderSubagentLine(info, 120), "\n")
	if strings.Contains(sgrSequence.ReplaceAllString(line, ""), "\x1b") || strings.Contains(line, "second") {
		t.Errorf("line has escape bytes or a second line: %q", line)
	}
	if !strings.Contains(line, "fix parser") {
		t.Errorf("line misses task: %q", line)
	}
}

func TestRunningTailTwoLines(t *testing.T) {
	m := New(nil, "main")
	sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: "t1", InputJSON: `{"task":"look"}`})
	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "t1"})
	for i := range 4 {
		id := fmt.Sprintf("c%d", i)
		sendEv(m, "c1", agent.Event{Kind: agent.EventToolCallDone, ToolName: "shell", ToolCallID: id, InputJSON: fmt.Sprintf(`{"command":"cmd%d"}`, i)})
		sendEv(m, "c1", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: id, Content: "ok"}})
	}
	sendEv(m, "c1", agent.Event{Kind: agent.EventUsageUpdated, Usage: &common.Usage{InputTokens: 1000, CacheReadTokens: 500, OutputTokens: 100}})
	// The child's "returned" entry is not a tool call.
	child := m.sessions["c1"]
	child.Timeline = append(child.Timeline, TimelineEntry{Kind: KindTool, ToolName: "returned"})

	e := &m.sessions["main"].Timeline[0]
	info := m.subagentInfoFor("main", e)
	if info.State != stateRunning || info.Tools != 4 {
		t.Fatalf("state %q tools %d, want running 4", info.State, info.Tools)
	}
	if info.Tail != [2]string{"shell cmd2", "shell cmd3"} {
		t.Errorf("Tail = %q, want the latest two, oldest first", info.Tail)
	}
	if info.CtxTokens != 1600 {
		t.Errorf("CtxTokens %d, want 1600", info.CtxTokens)
	}
	if n := len(renderSubagentLine(info, 120)); n != 3 {
		t.Errorf("running renders %d lines, want 3", n)
	}

	// rebuildViewport fills the entry, and the chat renders the line.
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.rebuildViewport()
	if e.Subagent == nil || e.Subagent.Tail != info.Tail {
		t.Fatalf("rebuildViewport did not fill Subagent: %+v", e.Subagent)
	}
	view := StripAnsi(m.View().Content)
	if !strings.Contains(view, "└ shell cmd3") || !strings.Contains(view, "│ shell cmd2") {
		t.Errorf("view misses the tail:\n%s", view)
	}

	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"})
	info = m.subagentInfoFor("main", e)
	if info.State != stateDone || info.Tail != ([2]string{}) {
		t.Errorf("after end: state %q tail %q, want done and no tail", info.State, info.Tail)
	}
	if n := len(renderSubagentLine(info, 120)); n != 1 {
		t.Errorf("done renders %d lines, want 1", n)
	}
	// The parent line updates on the child's event without a main event.
	if e.Subagent == nil || e.Subagent.State != stateDone {
		t.Errorf("entry info not refreshed on child end: %+v", e.Subagent)
	}
	if strings.Contains(StripAnsi(m.View().Content), "└ shell cmd3") {
		t.Error("tail still shown after the child ended")
	}
}

func TestSubagentElapsed(t *testing.T) {
	m := New(nil, "main")
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return start.Add(90*time.Second + 250*time.Millisecond) }
	m.sessions["c1"] = &SessionView{ID: "c1", Depth: 1, StartedAt: start, EndedAt: start.Add(65 * time.Second), EndReason: "done"}
	m.sessions["main"].Timeline = []TimelineEntry{{Kind: KindTool, ToolName: "subagent", Status: "success", ChildSessionID: "c1", Text: `{"task":"a"}`}}
	e := &m.sessions["main"].Timeline[0]
	if got := m.subagentInfoFor("main", e).Elapsed; got != 65*time.Second {
		t.Errorf("finished Elapsed = %v, want 65s", got)
	}
	// Resumed from file: EndedAt unknown.
	m.sessions["c1"].EndedAt = time.Time{}
	if got := m.subagentInfoFor("main", e).Elapsed; got != 0 {
		t.Errorf("unknown end: Elapsed = %v, want 0", got)
	}
	m.sessions["c1"].InFlight = true
	if got := m.subagentInfoFor("main", e).Elapsed; got != 90200*time.Millisecond {
		t.Errorf("running Elapsed = %v, want 1m30.2s", got)
	}
	// TPS is from the latest stats entry.
	m.sessions["c1"].Timeline = []TimelineEntry{
		{Kind: KindStats, TurnStats: &TurnStatsData{TPS: 10}},
		{Kind: KindStats, TurnStats: &TurnStatsData{TPS: 33}},
	}
	if got := m.subagentInfoFor("main", e).TPS; got != 33 {
		t.Errorf("TPS = %v, want 33", got)
	}
}

func TestFormatElapsed(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{400 * time.Millisecond, "0.4s"},
		{3200 * time.Millisecond, "3.2s"},
		{3299 * time.Millisecond, "3.2s"},
		{38 * time.Second, "38.0s"},
		{59990 * time.Millisecond, "59.9s"},
		{time.Minute, "1m00s"},
		{64 * time.Second, "1m04s"},
		{130 * time.Second, "2m10s"},
		{59*time.Minute + 59*time.Second, "59m59s"},
		{time.Hour, "1h00m"},
		{time.Hour + 5*time.Minute + 30*time.Second, "1h05m"},
		{26 * time.Hour, "26h00m"},
	}
	for _, c := range cases {
		if got := formatElapsed(c.d); got != c.want {
			t.Errorf("formatElapsed(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}

// TestResumedChildOldEntryDoesNotTick checks that while a resumed child runs
// again, its older (done) entry shows no running time, and only the new
// entry ticks.
func TestResumedChildOldEntryDoesNotTick(t *testing.T) {
	m := New(nil, "main")
	clock := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return clock }
	sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: "tu1", InputJSON: `{"task":"a"}`})
	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "tu1"})
	clock = clock.Add(5 * time.Second)
	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionEnded, EndReason: "done"})
	sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "tu1", Content: "r"}})
	tl := m.sessions["main"].Timeline
	if got := m.subagentInfoFor("main", &tl[0]).Elapsed; got != 5*time.Second {
		t.Fatalf("first run Elapsed = %v, want 5s", got)
	}

	sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: "tu2", InputJSON: `{"resume_id":"c1","task":"b"}`})
	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "tu2"})
	clock = clock.Add(7 * time.Second)
	tl = m.sessions["main"].Timeline
	old := m.subagentInfoFor("main", &tl[0])
	if old.State != stateDone || old.Elapsed != 0 {
		t.Errorf("old entry: state %q Elapsed %v, want done and 0", old.State, old.Elapsed)
	}
	cur := m.subagentInfoFor("main", &tl[len(tl)-1])
	if cur.State != stateRunning || cur.Elapsed != 7*time.Second {
		t.Errorf("new entry: state %q Elapsed %v, want running and 7s", cur.State, cur.Elapsed)
	}
}
