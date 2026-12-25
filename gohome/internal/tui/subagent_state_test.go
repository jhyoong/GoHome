package tui

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func TestSubagentStateTable(t *testing.T) {
	long := strings.Repeat("x", 100)
	cases := []struct {
		name       string
		entry      TimelineEntry
		child      *SessionView
		later      bool
		want       subagentState
		wantReason string
	}{
		{"waiting", TimelineEntry{Status: "pending"}, nil, false, stateWaiting, ""},
		{"skipped steered", TimelineEntry{Status: "error", ToolResult: "not run", Skip: common.SkipSteered}, nil, false, stateSkipped, "steered before it started"},
		{"skipped cancelled", TimelineEntry{Status: "error", ToolResult: "skipped", Skip: common.SkipCancelled}, nil, false, stateSkipped, "cancelled before it started"},
		{"skipped denied", TimelineEntry{Status: "error", ToolResult: "denied", Skip: common.SkipDenied}, nil, false, stateSkipped, "denied at approval"},
		{"skipped after deny", TimelineEntry{Status: "error", ToolResult: "skipped", Skip: common.SkipAfterDenied}, nil, false, stateSkipped, "an earlier call was denied"},
		{"skipped other", TimelineEntry{Status: "error", ToolResult: "boom\nsecond"}, nil, false, stateSkipped, "boom"},
		{"skipped no result", TimelineEntry{Status: "error"}, nil, false, stateSkipped, ""},
		{"skipped long", TimelineEntry{Status: "error", ToolResult: long}, nil, false, stateSkipped, long[:60]},
		{"running", TimelineEntry{Status: "pending"}, &SessionView{ChildRunning: true}, false, stateRunning, ""},
		{"done", TimelineEntry{Status: "success"}, &SessionView{EndReason: "done"}, false, stateDone, ""},
		{"failed", TimelineEntry{Status: "error", ToolResult: "bad\nmore"}, &SessionView{EndReason: "error"}, false, stateFailed, "bad"},
		{"failed long", TimelineEntry{Status: "error", ToolResult: long}, &SessionView{EndReason: "error"}, false, stateFailed, long[:60]},
		{"stopped", TimelineEntry{Status: "success"}, &SessionView{EndReason: "stopped"}, false, stateStopped, ""},
		{"cancelled", TimelineEntry{Status: "error"}, &SessionView{EndReason: "cancelled"}, false, stateCancelled, ""},
		{"parked", TimelineEntry{Status: "pending"}, &SessionView{EndReason: "parked"}, false, stateParked, ""},
		{"parked child killed after it went on", TimelineEntry{Status: "pending"}, &SessionView{}, false, stateParked, ""},
		{"parked child could not carry on", TimelineEntry{Status: "error", ToolResult: "could not carry on", hasResult: true}, &SessionView{EndReason: "parked"}, false, stateFailed, "could not carry on"},
		{"empty reason error", TimelineEntry{Status: "error", ToolResult: "e"}, &SessionView{}, false, stateFailed, "e"},
		{"empty reason success", TimelineEntry{Status: "success"}, &SessionView{}, false, stateDone, ""},
		{"older success", TimelineEntry{Status: "success"}, &SessionView{ChildRunning: true}, true, stateDone, ""},
		{"older error", TimelineEntry{Status: "error", ToolResult: "x"}, &SessionView{ChildRunning: true}, true, stateFailed, "x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := New(nil, "main")
			tc.entry.Kind = KindTool
			tc.entry.ToolName = "subagent"
			tc.entry.ToolUseID = "tu1"
			var tl []TimelineEntry
			if tc.child != nil {
				tc.entry.ChildSessionID = "c1"
				m.sessions["c1"] = tc.child
			}
			tl = append(tl, tc.entry)
			if tc.later {
				tl = append(tl, TimelineEntry{Kind: KindTool, ToolName: "subagent", ToolUseID: "tu2", ChildSessionID: "c1", Status: "pending"})
			}
			m.sessions["main"].Timeline = tl
			got, reason := m.subagentStateOf("main", &m.sessions["main"].Timeline[0])
			if got != tc.want || reason != tc.wantReason {
				t.Errorf("got (%q, %q), want (%q, %q)", got, reason, tc.want, tc.wantReason)
			}
		})
	}
}

func TestCancelWhileQueuedLeavesNoWaiting(t *testing.T) {
	m := New(nil, "main")
	for _, id := range []string{"t1", "t2", "t3"} {
		sendEv(m, "main", agent.Event{Kind: agent.EventToolCallDone, ToolName: "subagent", ToolCallID: id, InputJSON: `{"task":"a"}`})
	}
	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionStarted, ParentSessionID: "main", ToolCallID: "t1"})
	sendEv(m, "c1", agent.Event{Kind: agent.EventSessionEnded, EndReason: "cancelled"})
	sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: "t1", Content: "cancelled", IsError: true}})
	for _, id := range []string{"t2", "t3"} {
		sendEv(m, "main", agent.Event{Kind: agent.EventToolResult, Result: &agent.ToolResult{ToolUseID: id, Content: "skipped: cancelled", IsError: true}})
	}
	sendEv(m, "main", agent.Event{Kind: agent.EventRunDone})

	want := map[string]subagentState{"t1": stateCancelled, "t2": stateSkipped, "t3": stateSkipped}
	tl := m.sessions["main"].Timeline
	n := 0
	for i := range tl {
		e := &tl[i]
		if e.Kind != KindTool || e.ToolName != "subagent" {
			continue
		}
		n++
		got, _ := m.subagentStateOf("main", e)
		if got != want[e.ToolUseID] {
			t.Errorf("%s: state %q, want %q", e.ToolUseID, got, want[e.ToolUseID])
		}
	}
	if n != 3 {
		t.Errorf("found %d subagent entries, want 3", n)
	}
}
