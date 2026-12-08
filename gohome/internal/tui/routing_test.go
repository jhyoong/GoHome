package tui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// sendEvent delivers an agent event for sessionID through Model.Update.
func sendEvent(m *Model, sessionID string, kind agent.EventKind) {
	m.Update(AgentEventMsg{SessionID: sessionID, Ev: agent.Event{Kind: kind, SessionID: sessionID}})
}

// startRunWithChild submits a message on the main session and starts a
// subagent child linked to it. It returns the model and the child ID.
func startRunWithChild(t *testing.T) (*Model, string) {
	t.Helper()
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	typeRunes(m, "do the task")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventToolCallDone, SessionID: "main",
		ToolName: "subagent", ToolCallID: "t1", InputJSON: `{"task":"sub"}`,
	}})
	const childID = "main-sub-1"
	sendEvent(m, childID, agent.EventSessionStarted)
	sendEvent(m, childID, agent.EventSending)
	if m.childToParent[childID] != "main" {
		t.Fatalf("setup: child not linked to main")
	}
	return m, childID
}

// focusSession moves focus to id with Ctrl+Right.
func focusSession(t *testing.T, m *Model, id string) {
	t.Helper()
	for i := 0; i < len(m.order) && m.focused != id; i++ {
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	}
	if m.focused != id {
		t.Fatalf("focused = %q, want %q", m.focused, id)
	}
}

// TestEnterInRunningChildViewSteersChild verifies ADR-002: Enter in the view
// of a running subagent sends the text to the subagent steer channel, not to
// the main session.
func TestEnterInRunningChildViewSteersChild(t *testing.T) {
	m, childID := startRunWithChild(t)
	m.steerCh = make(chan string, 1)
	m.childSteerCh = make(chan string, 1)
	focusSession(t, m, childID)
	before := len(m.sessions[childID].Timeline)

	typeRunes(m, "hello child")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	select {
	case got := <-m.childSteerCh:
		if got != "hello child" {
			t.Errorf("child steer = %q, want %q", got, "hello child")
		}
	default:
		t.Fatal("nothing sent on the child steer channel")
	}
	select {
	case got := <-m.steerCh:
		t.Errorf("main steer channel got %q", got)
	default:
	}
	if m.statusMsg != "Message pending: the model reads it after the current step" {
		t.Errorf("statusMsg = %q", m.statusMsg)
	}
	if got := m.editor.Value(); got != "" {
		t.Errorf("editor = %q, want cleared", got)
	}
	// Pending until the agent reads it: not in the timeline yet.
	if n := len(m.sessions[childID].Timeline); n != before {
		t.Errorf("child timeline grew from %d to %d before delivery", before, n)
	}
	if got := m.sessions[childID].PendingSteer; got != "hello child" {
		t.Errorf("PendingSteer = %q, want %q", got, "hello child")
	}
	m.Update(AgentEventMsg{SessionID: childID, Ev: agent.Event{
		Kind: agent.EventSteerDelivered, SessionID: childID, SteerText: "hello child",
	}})
	tl := m.sessions[childID].Timeline
	if len(tl) != before+1 || tl[len(tl)-1].Kind != KindUser || tl[len(tl)-1].Text != "hello child" {
		t.Errorf("child timeline does not end with the steer message: %+v", tl)
	}
	if got := m.sessions[childID].PendingSteer; got != "" {
		t.Errorf("PendingSteer = %q after delivery, want empty", got)
	}
	if len(m.pendingMessages) != 0 {
		t.Errorf("pending = %v, want empty", m.pendingMessages)
	}
}

// TestEnterInChildViewSteerPending verifies that a second steer is refused
// while the first one has not been read yet, and the text is kept.
func TestEnterInChildViewSteerPending(t *testing.T) {
	m, childID := startRunWithChild(t)
	m.childSteerCh = make(chan string, 1)
	m.childSteerCh <- "first"
	focusSession(t, m, childID)

	typeRunes(m, "second")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if want := "A message is already waiting for the subagent"; m.statusMsg != want {
		t.Errorf("statusMsg = %q, want %q", m.statusMsg, want)
	}
	if got := m.editor.Value(); got != "second" {
		t.Errorf("editor = %q, want text kept", got)
	}
}

// TestEnterInChildViewIsRefused verifies that a finished subagent view is
// read-only: Enter shows a status message, keeps the editor text and sends
// nothing.
func TestEnterInChildViewIsRefused(t *testing.T) {
	m, childID := startRunWithChild(t)
	m.childSteerCh = make(chan string, 1)
	sendEvent(m, childID, agent.EventRunDone)
	focusSession(t, m, childID)
	before := len(m.sessions[childID].Timeline)

	typeRunes(m, "hello child")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.statusMsg != "switch to the main session to send" {
		t.Errorf("statusMsg = %q", m.statusMsg)
	}
	if got := m.editor.Value(); got != "hello child" {
		t.Errorf("editor = %q, want text kept", got)
	}
	if n := len(m.sessions[childID].Timeline); n != before {
		t.Errorf("child timeline grew from %d to %d", before, n)
	}
	if len(m.pendingMessages) != 0 {
		t.Errorf("pending = %v, want empty", m.pendingMessages)
	}
	select {
	case got := <-m.inputCh:
		t.Errorf("input sent from child view: %q", got)
	default:
	}
	select {
	case got := <-m.childSteerCh:
		t.Errorf("steer sent to a finished child: %q", got)
	default:
	}
}

// TestCancelWithChildFocused verifies that cancelling from a subagent view
// cancels the main run: the main session and its child stop being in flight
// and "Cancelled." is added to the main session.
func TestCancelWithChildFocused(t *testing.T) {
	m, childID := startRunWithChild(t)
	var cancelled []string
	m.SetSlashCallbacks(SlashCallbacks{CancelSession: func(id string) { cancelled = append(cancelled, id) }})
	focusSession(t, m, childID)

	pressKey(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	main, child := m.sessions["main"], m.sessions[childID]
	if main.InFlight || child.InFlight {
		t.Errorf("InFlight: main=%v child=%v, want both false", main.InFlight, child.InFlight)
	}
	if len(cancelled) != 1 || cancelled[0] != "main" {
		t.Errorf("CancelSession calls = %v, want [main]", cancelled)
	}
	if last := main.Timeline[len(main.Timeline)-1]; last.Kind != KindNotice || last.Text != "Cancelled." {
		t.Errorf("main last entry = %+v, want Cancelled. notice", last)
	}
	for _, e := range child.Timeline {
		if e.Text == "Cancelled." {
			t.Error("Cancelled. notice added to the child session")
		}
	}
	if m.spinner.Active() {
		t.Error("spinner still active after cancel")
	}
}

// TestQueueFollowsMainRun verifies that a child's RunDone and SessionEnded do
// not drain the queue or stop the spinner, and that the main RunDone drains
// the queue into the main session while a child view is focused.
func TestQueueFollowsMainRun(t *testing.T) {
	m, childID := startRunWithChild(t)
	typeRunes(m, "queued msg")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.pendingMessages) != 1 {
		t.Fatalf("setup: pending = %v", m.pendingMessages)
	}
	focusSession(t, m, childID)

	sendEvent(m, childID, agent.EventRunDone)
	m.Update(AgentEventMsg{SessionID: childID, Ev: agent.Event{
		Kind: agent.EventSessionEnded, SessionID: childID, EndReason: "done",
	}})

	if len(m.pendingMessages) != 1 {
		t.Errorf("child RunDone drained the queue: pending = %v", m.pendingMessages)
	}
	if !m.spinner.Active() {
		t.Error("child RunDone stopped the spinner")
	}
	child := m.sessions[childID]
	for _, e := range child.Timeline {
		if e.Kind == KindUser && e.Text == "queued msg" {
			t.Error("queued message added to the child session")
		}
	}

	sendEvent(m, "main", agent.EventRunDone)

	if len(m.pendingMessages) != 0 {
		t.Errorf("main RunDone did not drain the queue: pending = %v", m.pendingMessages)
	}
	main := m.sessions["main"]
	if last := main.Timeline[len(main.Timeline)-1]; last.Kind != KindUser || last.Text != "queued msg" {
		t.Errorf("main last entry = %+v, want queued user message", last)
	}
	if !main.InFlight {
		t.Error("main not in flight after the queue was sent")
	}
	if !m.spinner.Active() {
		t.Error("spinner stopped while the queued run is starting")
	}
	select {
	case got := <-m.inputCh:
		t.Errorf("queued input sent before its cmd ran: %q", got)
	default:
	}
}

// TestStaleRunDoneKeepsNextRunInFlight verifies that a RunDone from a
// cancelled run does not end the run the user started after the cancel.
func TestStaleRunDoneKeepsNextRunInFlight(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	typeRunes(m, "first")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	pressKey(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	main := m.sessions["main"]
	if main.InFlight {
		t.Fatal("main still in flight right after cancel")
	}

	typeRunes(m, "second")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !main.InFlight {
		t.Fatal("second message did not start a run")
	}
	// A steer is not possible without a frontend, so this goes to the queue.
	typeRunes(m, "third")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	// The cancelled run's RunDone arrives late.
	sendEvent(m, "main", agent.EventRunDone)

	if !main.InFlight {
		t.Error("stale RunDone cleared InFlight for the next run")
	}
	if !m.spinner.Active() {
		t.Error("stale RunDone stopped the spinner")
	}
	if len(m.pendingMessages) != 1 {
		t.Errorf("stale RunDone drained the queue: pending = %v", m.pendingMessages)
	}

	// The second run's RunDone drains the queue.
	sendEvent(m, "main", agent.EventRunDone)
	if len(m.pendingMessages) != 0 {
		t.Errorf("pending = %v, want drained", m.pendingMessages)
	}
	if !main.InFlight {
		t.Error("main not in flight after the queue was sent")
	}

	// The queued run's RunDone ends the run.
	sendEvent(m, "main", agent.EventRunDone)
	if main.InFlight || m.spinner.Active() {
		t.Errorf("after last RunDone: InFlight=%v spinner=%v, want both false", main.InFlight, m.spinner.Active())
	}
}

// TestSessionSwitchRefusedWhileInFlight verifies that /new and /resume are
// refused while the main run is in flight.
func TestSessionSwitchRefusedWhileInFlight(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	var calls int
	m.SetSlashCallbacks(SlashCallbacks{
		NewSession:   func() (string, error) { calls++; return "other", nil },
		ListSessions: func() ([]session.Listing, error) { calls++; return []session.Listing{{ID: "old"}}, nil },
	})
	typeRunes(m, "work")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	for _, cmd := range []string{"/new", "/resume"} {
		typeRunes(m, cmd)
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.focused != "main" {
			t.Errorf("%s: focused = %q, want main", cmd, m.focused)
		}
		if want := cmd + ": cancel the run first"; m.statusMsg != want {
			t.Errorf("%s: statusMsg = %q, want %q", cmd, m.statusMsg, want)
		}
		if m.activeModal != nil {
			t.Errorf("%s: a modal was opened", cmd)
		}
	}
	if calls != 0 {
		t.Errorf("session callbacks called %d times, want 0", calls)
	}
}

// TestOldMainViewReadOnlyAfterNew verifies that after /new the previous main
// view refuses Enter instead of sending a run nobody will finish.
func TestOldMainViewReadOnlyAfterNew(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.SetSlashCallbacks(SlashCallbacks{
		NewSession: func() (string, error) { return "fresh", nil },
	})
	typeRunes(m, "/new")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.mainID != "fresh" {
		t.Fatalf("mainID = %q, want fresh", m.mainID)
	}

	m.focused = "main"
	typeRunes(m, "hello")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.sessions["main"].InFlight {
		t.Error("old view is in flight")
	}
	if m.mainRuns != 0 {
		t.Errorf("mainRuns = %d, want 0", m.mainRuns)
	}
	if got := m.editor.Value(); got != "hello" {
		t.Errorf("editor = %q, want text kept", got)
	}
	if want := "switch to the main session to send"; m.statusMsg != want {
		t.Errorf("statusMsg = %q, want %q", m.statusMsg, want)
	}
}

// TestMainErrorKeepsRunInFlightWhileRunsOutstanding verifies that an error
// event does not end the run while a RunDone is still expected.
func TestMainErrorKeepsRunInFlightWhileRunsOutstanding(t *testing.T) {
	for _, kind := range []agent.EventKind{agent.EventError, agent.EventToolDenied} {
		m := New(nil, "main")
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		typeRunes(m, "work")
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.mainRuns != 1 {
			t.Fatalf("mainRuns = %d, want 1", m.mainRuns)
		}

		sendEvent(m, "main", kind)
		if !m.mainSession().InFlight {
			t.Errorf("kind %v: main not in flight with a run outstanding", kind)
		}
		pressKey(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		if m.mainSession().InFlight {
			t.Errorf("kind %v: Ctrl+C did not cancel the run", kind)
		}
	}
}

// TestEventErrorMarksPendingToolsFailed verifies that a stream error turns
// tool entries that never got a result from pending to error, and leaves
// finished entries alone.
func TestEventErrorMarksPendingToolsFailed(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.handleAgentEvent(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventToolCallDone, ToolCallID: "t1", ToolName: "shell",
		InputJSON: `{"command":"ls"}`,
	}})
	m.handleAgentEvent(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventToolCallDone, ToolCallID: "t2", ToolName: "shell",
		InputJSON: `{"command":"pwd"}`,
	}})
	m.handleAgentEvent(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind:   agent.EventToolResult,
		Result: &agent.ToolResult{ToolUseID: "t1", Content: "ok"},
	}})

	m.handleAgentEvent(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventError, Err: errors.New("stream ended early"),
	}})

	got := map[string]string{}
	for _, e := range m.mainSession().Timeline {
		if e.Kind != KindTool {
			continue
		}
		got[e.ToolUseID] = e.Status
	}
	want := map[string]string{"t1": "success", "t2": "error"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("status[%s] = %q, want %q", k, got[k], v)
		}
	}
}

// A denial that stops a subagent says the main session continues, not that
// the subagent waits for input.
func TestToolDeniedNoticeInChildView(t *testing.T) {
	m, childID := startRunWithChild(t)
	sendEvent(m, childID, agent.EventToolDenied)
	sendEvent(m, "main", agent.EventToolDenied)
	last := func(id string) string {
		tl := m.sessions[id].Timeline
		return tl[len(tl)-1].Text
	}
	if got, want := last(childID), "Tool call denied. The subagent stopped; the main session continues."; got != want {
		t.Errorf("child notice = %q, want %q", got, want)
	}
	if got, want := last("main"), "Tool call denied. Waiting for your input."; got != want {
		t.Errorf("main notice = %q, want %q", got, want)
	}
}

// TestCompactSlashCommand checks that /compact sends the compact request to
// the agent when idle, and is refused while a run is active.
func TestCompactSlashCommand(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

	cmd := m.handleSlashCommand("/compact")
	if cmd == nil {
		t.Fatal("no command returned")
	}
	if m.mainRuns != 1 || !m.mainSession().InFlight || !m.spinner.Active() {
		t.Errorf("mainRuns=%d InFlight=%v spinner=%v, want a run in flight", m.mainRuns, m.mainSession().InFlight, m.spinner.Active())
	}
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range batch {
			if c != nil {
				c()
			}
		}
	}
	select {
	case got := <-m.inputCh:
		if got != agent.CompactRequest {
			t.Errorf("input = %q, want the compact request", got)
		}
	default:
		t.Fatal("no compact request sent")
	}

	// While it runs, a second /compact is refused.
	if cmd := m.handleSlashCommand("/compact"); cmd != nil {
		t.Error("second /compact returned a command")
	}
	if want := "/compact: wait for the run to finish, or /cancel it"; m.statusMsg != want {
		t.Errorf("statusMsg = %q, want %q", m.statusMsg, want)
	}
	if m.mainRuns != 1 {
		t.Errorf("mainRuns = %d, want 1", m.mainRuns)
	}

	// RunDone from CompactNow ends it.
	sendEvent(m, "main", agent.EventRunDone)
	if m.runActive() || m.spinner.Active() {
		t.Errorf("after RunDone: runActive=%v spinner=%v, want both false", m.runActive(), m.spinner.Active())
	}
}

// TestCompactedNoticeShowsSmallCounts checks that counts under 1000 tokens are
// shown as numbers, not rounded down to "0k".
func TestCompactedNoticeShowsSmallCounts(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventCompacted, SessionID: "main", CompactBefore: 361, CompactAfter: 160}})
	tl := m.sessions["main"].Timeline
	if len(tl) == 0 || tl[len(tl)-1].Text != "Context compacted: 361 -> 160 tokens" {
		t.Errorf("timeline = %+v, want the small counts", tl)
	}
}
