package tui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func sendEvent(m *Model, sessionID string, kind agent.EventKind) {
	m.Update(AgentEventMsg{SessionID: sessionID, Ev: agent.Event{Kind: kind, SessionID: sessionID}})
}

func startRunWithChild(t *testing.T) (*Model, string) {
	t.Helper()
	m := sizedModel(80, 24)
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

func focusSession(t *testing.T, m *Model, id string) {
	t.Helper()
	for i := 0; i < len(m.order) && m.focused != id; i++ {
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	}
	if m.focused != id {
		t.Fatalf("focused = %q, want %q", m.focused, id)
	}
}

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
	if m.statusText() != "Message pending: the model reads it after the current step" {
		t.Errorf("statusMsg = %q", m.statusText())
	}
	if got := m.editor.Value(); got != "" {
		t.Errorf("editor = %q, want cleared", got)
	}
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
		t.Errorf("pending = %v, want empty", m.queuedTexts())
	}
}

func TestEnterInChildViewSteerPending(t *testing.T) {
	m, childID := startRunWithChild(t)
	m.childSteerCh = make(chan string, 1)
	m.childSteerCh <- "first"
	focusSession(t, m, childID)

	typeRunes(m, "second")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if want := "A message is already waiting for the subagent"; m.statusText() != want {
		t.Errorf("statusMsg = %q, want %q", m.statusText(), want)
	}
	if got := m.editor.Value(); got != "second" {
		t.Errorf("editor = %q, want text kept", got)
	}
}

func TestEnterInChildViewIsRefused(t *testing.T) {
	m, childID := startRunWithChild(t)
	m.childSteerCh = make(chan string, 1)
	sendEvent(m, childID, agent.EventRunDone)
	focusSession(t, m, childID)
	before := len(m.sessions[childID].Timeline)

	typeRunes(m, "hello child")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.statusText() != "switch to the main session to send" {
		t.Errorf("statusMsg = %q", m.statusText())
	}
	if got := m.editor.Value(); got != "hello child" {
		t.Errorf("editor = %q, want text kept", got)
	}
	if n := len(m.sessions[childID].Timeline); n != before {
		t.Errorf("child timeline grew from %d to %d", before, n)
	}
	if len(m.pendingMessages) != 0 {
		t.Errorf("pending = %v, want empty", m.queuedTexts())
	}
	select {
	case got := <-m.inputCh:
		t.Errorf("input sent from child view: %+v", got)
	default:
	}
	select {
	case got := <-m.childSteerCh:
		t.Errorf("steer sent to a finished child: %q", got)
	default:
	}
}

func TestCancelWithChildFocused(t *testing.T) {
	m, childID := startRunWithChild(t)
	cancelled := 0
	m.SetSlashCallbacks(SlashCallbacks{CancelSession: func() { cancelled++ }})
	focusSession(t, m, childID)

	pressKey(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})

	main, child := m.sessions["main"], m.sessions[childID]
	if m.run != runStopping || child.ChildRunning {
		t.Errorf("run state %v, child running %v; want stopping and false", m.run, child.ChildRunning)
	}
	if cancelled != 1 {
		t.Errorf("CancelSession calls = %d, want 1", cancelled)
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

func TestQueueFollowsMainRun(t *testing.T) {
	m, childID := startRunWithChild(t)
	typeRunes(m, "queued msg")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(m.pendingMessages) != 1 {
		t.Fatalf("setup: pending = %v", m.queuedTexts())
	}
	focusSession(t, m, childID)

	sendEvent(m, childID, agent.EventRunDone)
	m.Update(AgentEventMsg{SessionID: childID, Ev: agent.Event{
		Kind: agent.EventSessionEnded, SessionID: childID, EndReason: "done",
	}})

	if len(m.pendingMessages) != 1 {
		t.Errorf("child RunDone drained the queue: pending = %v", m.queuedTexts())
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
		t.Errorf("main RunDone did not drain the queue: pending = %v", m.queuedTexts())
	}
	main := m.sessions["main"]
	if last := main.Timeline[len(main.Timeline)-1]; last.Kind != KindUser || last.Text != "queued msg" {
		t.Errorf("main last entry = %+v, want queued user message", last)
	}
	if m.run != runRunning {
		t.Error("main not in flight after the queue was sent")
	}
	if !m.spinner.Active() {
		t.Error("spinner stopped while the queued run is starting")
	}
	select {
	case got := <-m.inputCh:
		t.Errorf("queued input sent before its cmd ran: %+v", got)
	default:
	}
}

func TestOnlyOneRunIsOutstanding(t *testing.T) {
	m := sizedModel(80, 24)
	submit(m, "first")
	pressKey(m, ctrlCKey)
	submit(m, "second")
	submit(m, "third")
	if m.run != runStopping || len(m.pendingMessages) != 2 {
		t.Fatalf("run state %v, queue %v; want both messages to wait", m.run, m.queuedTexts())
	}

	runDone(m)
	if m.run != runRunning || !m.spinner.Active() || len(m.pendingMessages) != 0 {
		t.Errorf("run state %v, queue %v; want one new run", m.run, m.queuedTexts())
	}

	runDone(m)
	if m.runActive() || m.spinner.Active() {
		t.Errorf("run state %v; want idle", m.run)
	}
}

func TestSessionSwitchRefusedWhileInFlight(t *testing.T) {
	m := sizedModel(80, 24)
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
		if want := cmd + ": cancel the run first"; m.statusText() != want {
			t.Errorf("%s: statusMsg = %q, want %q", cmd, m.statusText(), want)
		}
		if m.activeModal != nil {
			t.Errorf("%s: a modal was opened", cmd)
		}
	}
	if calls != 0 {
		t.Errorf("session callbacks called %d times, want 0", calls)
	}
}

func TestNewDropsTheOldView(t *testing.T) {
	m := sizedModel(80, 24)
	m.SetSlashCallbacks(SlashCallbacks{
		NewSession: func() (string, error) { return "fresh", nil },
	})
	submit(m, "/new")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	if m.mainID != "fresh" || m.focused != "fresh" || len(m.sessions) != 1 || len(m.order) != 1 {
		t.Fatalf("main %q, focused %q, views %v; want only fresh", m.mainID, m.focused, m.order)
	}

	submit(m, "hello")
	if tl := m.sessions["fresh"].Timeline; !m.runActive() || len(tl) != 1 || tl[0].Text != "hello" {
		t.Errorf("run active %v, timeline %+v; want hello sent in fresh", m.runActive(), tl)
	}
}

func TestFailedSessionSwitchShowsTheError(t *testing.T) {
	m := sizedModel(80, 24)
	errSwitch := errors.New("a run is active")
	m.SetSlashCallbacks(SlashCallbacks{
		NewSession:   func() (string, error) { return "", errSwitch },
		ListSessions: func() ([]session.Listing, error) { return []session.Listing{{ID: "old"}}, nil },
		ResumeSession: func(session.Listing) (*session.Session, []*session.Session, error) {
			return nil, nil, errSwitch
		},
	})
	for _, cmd := range []string{"/new", "/resume"} {
		submit(m, cmd)
		if cmd == "/resume" {
			pressKey(m, enterKey)
		}
		if want := cmd + ": a run is active"; m.statusText() != want {
			t.Errorf("statusMsg = %q, want %q", m.statusText(), want)
		}
		if m.mainID != "main" || m.focused != "main" || m.activeModal != nil {
			t.Errorf("%s: main %q, focused %q, modal open %v; want main, no modal", cmd, m.mainID, m.focused, m.activeModal != nil)
		}
	}
	submit(m, "hello")
	if !m.runActive() {
		t.Error("the current session takes no message after a failed switch")
	}
}

func TestMainErrorKeepsRunInFlightWhileRunsOutstanding(t *testing.T) {
	for _, kind := range []agent.EventKind{agent.EventError, agent.EventToolDenied} {
		m := sizedModel(80, 24)
		typeRunes(m, "work")
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.run != runRunning {
			t.Fatalf("run state = %v, want running", m.run)
		}

		sendEvent(m, "main", kind)
		if m.run != runRunning {
			t.Errorf("kind %v: main not in flight with a run outstanding", kind)
		}
		pressKey(m, tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		if m.run != runStopping {
			t.Errorf("kind %v: Ctrl+C did not cancel the run", kind)
		}
	}
}

func TestEventErrorMarksPendingToolsFailed(t *testing.T) {
	m := sizedModel(80, 24)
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

func TestCompactSlashCommand(t *testing.T) {
	m := sizedModel(80, 24)

	cmd := m.handleSlashCommand("/compact")
	if cmd == nil {
		t.Fatal("no command returned")
	}
	if m.run != runRunning || !m.spinner.Active() {
		t.Errorf("run state %v spinner=%v, want a running run", m.run, m.spinner.Active())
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
		if !got.Compact || got.Text != "" {
			t.Errorf("input = %+v, want the compact request", got)
		}
	default:
		t.Fatal("no compact request sent")
	}

	if cmd := m.handleSlashCommand("/compact"); cmd != nil {
		t.Error("second /compact returned a command")
	}
	if want := "/compact: wait for the run to finish, or /cancel it"; m.statusText() != want {
		t.Errorf("statusMsg = %q, want %q", m.statusText(), want)
	}
	if m.run != runRunning {
		t.Errorf("run state = %v, want running", m.run)
	}

	sendEvent(m, "main", agent.EventRunDone)
	if m.runActive() || m.spinner.Active() {
		t.Errorf("after RunDone: runActive=%v spinner=%v, want both false", m.runActive(), m.spinner.Active())
	}
}

func TestCompactedNoticeShowsSmallCounts(t *testing.T) {
	m := sizedModel(80, 24)
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventCompacted, SessionID: "main", CompactBefore: 361, CompactAfter: 160}})
	tl := m.sessions["main"].Timeline
	if len(tl) == 0 || tl[len(tl)-1].Text != "Context compacted: 361 -> 160 tokens" {
		t.Errorf("timeline = %+v, want the small counts", tl)
	}
}

func TestUnknownSessionMakesNoView(t *testing.T) {
	m := sizedModel(80, 24)
	for _, kind := range []agent.EventKind{agent.EventTokenDelta, agent.EventToolCallDone, agent.EventToolResult,
		agent.EventNotice, agent.EventError, agent.EventRunDone, agent.EventSessionEnded, agent.EventRewound} {
		m.Update(AgentEventMsg{SessionID: "gone", Ev: agent.Event{Kind: kind, Notice: "late", TextDelta: "late", RewoundText: "late"}})
	}
	m.AddTimelineEntry("gone", TimelineEntry{Kind: KindNotice, Text: "late"})
	m.addNotice("gone", "late")
	if len(m.sessions) != 1 || len(m.order) != 1 || len(m.mainSession().Timeline) != 0 || m.editor.Value() != "" {
		t.Errorf("sessions %v, main %+v, editor %q; want nothing changed", m.order, m.mainSession().Timeline, m.editor.Value())
	}
}
