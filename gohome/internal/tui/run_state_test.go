package tui

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

func submitCmd(m *Model, text string) tea.Cmd {
	typeRunes(m, text)
	return update(m, enterKey)
}

func sentRun(t *testing.T) *Model {
	t.Helper()
	m := sizedModel(80, 24)
	m.steerCh = make(chan string, 1)
	if got := sentInputs(m, submitCmd(m, "do the task")); len(got) != 1 {
		t.Fatalf("setup: inputs = %+v, want one", got)
	}
	return m
}

func stoppingRun(t *testing.T) *Model {
	t.Helper()
	m := sentRun(t)
	m.cancelRun()
	return m
}

func countEntries(m *Model, text string) int {
	n := 0
	for _, e := range m.mainSession().Timeline {
		if e.Text == text {
			n++
		}
	}
	return n
}

func requireStopping(t *testing.T, m *Model) {
	t.Helper()
	if m.run != runStopping || strings.Contains(viewText(m), "Esc Esc to cancel") {
		t.Errorf("run state %v; want a run that is stopping, without a spinner:\n%s", m.run, viewText(m))
	}
	if n := countEntries(m, "Cancelled."); n != 1 {
		t.Errorf("%d \"Cancelled.\" lines, want 1", n)
	}
}

func TestStopping_SecondCancelReturnsWaitingMessage(t *testing.T) {
	cancels := map[string]func(*Model){
		"/cancel": func(m *Model) { submit(m, "/cancel") },
		"Ctrl+C":  func(m *Model) { m.lastCtrlC = time.Time{}; pressKey(m, ctrlCKey) },
		"Esc":     func(m *Model) { pressKey(m, escKey) },
	}
	for name, cancel := range cancels {
		runBubble(t, name, func(t *testing.T) {
			m := stoppingRun(t)
			requireNoInput(t, m, submitCmd(m, "next"))
			submit(m, "and then")
			requireStopping(t, m)

			cancel(m)

			requireStopping(t, m)
			if got, want := m.editor.Value(), "next\nand then"; got != want {
				t.Errorf("editor = %q, want %q", got, want)
			}
			if m.statusText() != unsentBackMsg {
				t.Errorf("statusMsg = %q, want %q", m.statusText(), unsentBackMsg)
			}
			requireNoInput(t, m, runDone(m))
			if m.runActive() {
				t.Error("run active after RunDone")
			}
		})
	}
}

func TestStopping_WaitingMessageRunsAfterRunDone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := stoppingRun(t)
		requireNoInput(t, m, submitCmd(m, "next"))
		rewind(m, "do the task")

		got := sentInputs(m, runDone(m))
		if len(got) != 1 || got[0].Text != "next" || got[0].Cancelled() {
			t.Fatalf("inputs = %+v, want next, not cancelled", got)
		}
		if m.run != runRunning {
			t.Error("the next run is not running")
		}
		if tl := m.mainSession().Timeline; len(tl) != 1 || tl[0].Text != "next" {
			t.Errorf("timeline = %+v, want only the new prompt", tl)
		}
		if got := m.editor.Value(); got != "do the task" {
			t.Errorf("editor = %q, want the cancelled message", got)
		}
	})
}

func TestCancel_BelongsToTheInputNotYetTaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := sentRun(t)
		submit(m, "steer")
		<-m.steerCh
		m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventSteerDelivered, SteerText: "steer"}})
		m.SetPendingMessages([]string{"queued"})
		send := runDone(m)

		m.cancelRun()

		got := sentInputs(m, send)
		if len(got) != 1 || got[0].Text != "queued" || !got[0].Cancelled() {
			t.Fatalf("inputs = %+v, want queued, cancelled", got)
		}
		rewind(m, "queued")
		if got := m.editor.Value(); got != "queued" {
			t.Errorf("editor = %q, want the message back", got)
		}
		runDone(m)
		m.editor.SetValue("")

		got = sentInputs(m, submitCmd(m, "fresh"))
		if len(got) != 1 || got[0].Text != "fresh" || got[0].Cancelled() {
			t.Errorf("inputs = %+v, want fresh, not cancelled", got)
		}
	})
}

func TestStopping_LateEventsKeepItStopping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := stoppingRun(t)
		reply := make(chan guard.ApprovalDecision, 1)
		late := []tea.Msg{
			AgentEventMsg{SessionID: "main", Ev: tokenDelta("main", "late")},
			AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventThinkingDelta, ThinkingDelta: "late"}},
			AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventSending}},
			AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventToolDenied}},
			AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventError}},
			ApprovalReqOn(guard.ApprovalRequest{SessionID: "main", Tool: "shell"}, reply),
		}
		for _, msg := range late {
			m.Update(msg)
			requireStopping(t, m)
		}
		m.resolveApproval(guard.ApprovalDecision{Outcome: guard.AllowOnce})
		requireStopping(t, m)
		runDone(m)
		if m.runActive() {
			t.Error("run active after RunDone")
		}
	})
}

func TestStopping_Commands(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := stoppingRun(t)
		calls := 0
		m.SetSlashCallbacks(SlashCallbacks{
			NewSession:    func() (string, error) { calls++; return "other", nil },
			ListSessions:  func() ([]session.Listing, error) { calls++; return []session.Listing{{ID: "old"}}, nil },
			CancelSession: func() { calls++ },
		})
		const stopping = "the run is still stopping"
		for _, cmd := range []string{"/new", "/resume", "/compact"} {
			requireNoInput(t, m, submitCmd(m, cmd))
			if want := cmd + ": " + stopping; m.statusText() != want {
				t.Errorf("statusMsg = %q, want %q", m.statusText(), want)
			}
			requireStopping(t, m)
		}
		submit(m, "/cancel")
		if !strings.Contains(m.statusText(), "still stopping") {
			t.Errorf("/cancel: statusMsg = %q", m.statusText())
		}
		requireStopping(t, m)
		pressKey(m, ctrlCKey)
		if !strings.Contains(m.statusText(), "still stopping") || strings.Contains(m.statusText(), "quit") {
			t.Errorf("Ctrl+C: statusMsg = %q", m.statusText())
		}
		requireStopping(t, m)
		if calls != 0 {
			t.Errorf("%d callbacks called, want 0", calls)
		}
	})
}

func TestParkedAndCompactRunsStartAndEnd(t *testing.T) {
	starts := map[string]func(*testing.T) (*Model, tea.Cmd){
		"parked": func(t *testing.T) (*Model, tea.Cmd) {
			m := parkedModel(t)
			return m, m.Init()
		},
		"compact": func(*testing.T) (*Model, tea.Cmd) {
			m := sizedModel(80, 24)
			return m, submitCmd(m, "/compact")
		},
	}
	for name, start := range starts {
		runBubble(t, name, func(t *testing.T) {
			m, cmd := start(t)
			if m.run != runRunning {
				t.Fatal("not running after the start")
			}
			m.cancelRun()
			requireStopping(t, m)
			if got := sentInputs(m, cmd); len(got) != 1 || !got[0].Cancelled() {
				t.Errorf("inputs = %+v, want one, cancelled", got)
			}
			requireNoInput(t, m, submitCmd(m, "next"))
			requireStopping(t, m)
			if got := sentInputs(m, runDone(m)); len(got) != 1 || got[0].Text != "next" {
				t.Errorf("inputs = %+v, want next", got)
			}
			runDone(m)
			if m.runActive() {
				t.Error("run active after RunDone")
			}
		})
	}
}

func TestUnsentMessagesReturnInWrittenOrder(t *testing.T) {
	ends := map[string]func(*Model) tea.Cmd{
		"deny and stop": func(m *Model) tea.Cmd {
			sendEvent(m, "main", agent.EventToolDenied)
			return runDone(m)
		},
		"error": func(m *Model) tea.Cmd {
			sendEvent(m, "main", agent.EventError)
			return runDone(m)
		},
		"cancel": func(m *Model) tea.Cmd { m.cancelRun(); return runDone(m) },
		"Esc":    func(m *Model) tea.Cmd { pressKey(m, escKey); return runDone(m) },
	}
	for name, end := range ends {
		runBubble(t, name, func(t *testing.T) {
			m := sentRun(t)
			for _, s := range []string{"read", "one", "removed"} {
				submit(m, s)
			}
			pressKey(m, ctrlDMsg())
			<-m.steerCh
			m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventSteerDelivered, SteerText: "read"}})
			for _, s := range []string{"two", "three"} {
				submit(m, s)
			}
			if m.mainSession().PendingSteer != "two" || !slices.Equal(m.queuedTexts(), []string{"one", "three"}) {
				t.Fatalf("setup: steer %q, queue %v", m.mainSession().PendingSteer, m.queuedTexts())
			}
			typeRunes(m, "draft")

			requireNoInput(t, m, end(m))

			if got, want := m.editor.Value(), "one\ntwo\nthree\ndraft"; got != want {
				t.Errorf("editor = %q, want %q", got, want)
			}
			if m.runActive() || m.mainSession().PendingSteer != "" || len(m.pendingMessages) != 0 {
				t.Errorf("left over: active %v, steer %q, queue %v", m.runActive(), m.mainSession().PendingSteer, m.queuedTexts())
			}
			requireEmpty(t, m.steerCh)
		})
	}
}

func TestDenyStopWithoutSteerSendsTheQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := sentRun(t)
		m.SetPendingMessages([]string{"one", "two"})
		sendEvent(m, "main", agent.EventToolDenied)
		if got := sentInputs(m, runDone(m)); len(got) != 1 || got[0].Text != "one\ntwo" {
			t.Errorf("inputs = %+v, want the queue as one message", got)
		}
		if last := lastEntry(t, m.mainSession()); last.Kind != KindUser || last.Text != "one\ntwo" || len(m.pendingMessages) != 0 {
			t.Errorf("last entry = %+v, queue %v; want one message and an empty queue", last, m.queuedTexts())
		}
	})
}

func TestStopping_CancelClosesTheBackgroundMenu(t *testing.T) {
	m, calls := menuModel(t, nil)
	m.cancelRun()
	m.Update(ctrlZ)
	if !m.backgroundMenuOpen() {
		t.Fatal("setup: no menu while the run is stopping")
	}
	late := sendReq(m, bgShellReq)
	requireNoReply(t, late)

	m.Update(ctrlCKey)

	if d := requireReply(t, late); d.Outcome != guard.Deny {
		t.Errorf("outcome = %v, want deny", d.Outcome)
	}
	if m.backgroundMenuOpen() || m.promptOpen() || len(*calls) != 0 {
		t.Errorf("menu %v, prompt %v, calls %v; want both closed", m.backgroundMenuOpen(), m.promptOpen(), *calls)
	}
	requireStopping(t, m)
}

func TestStopping_StatusTexts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := sentRun(t)
		pressKey(m, ctrlCKey)
		if want := "Cancelled. Press Ctrl+C twice quickly to quit"; m.statusText() != want {
			t.Errorf("first Ctrl+C: statusMsg = %q, want %q", m.statusText(), want)
		}
		requireStopping(t, m)

		submit(m, "next")
		if want := "Message queued: the run is still stopping"; m.statusText() != want {
			t.Errorf("statusMsg = %q, want %q", m.statusText(), want)
		}
		if v := viewText(m); !strings.Contains(v, "Message queued: the run is still stopping") {
			t.Errorf("view:\n%s", v)
		}
		runDone(m)
		if m.statusText() != "" {
			t.Errorf("statusMsg = %q after the run ended, want it cleared", m.statusText())
		}

		pressKey(m, ctrlCKey)
		if _, cmd := m.Update(ctrlCKey); !isQuit(cmd) {
			t.Error("Ctrl+C twice quickly does not quit")
		}
	})
}

func TestCancelReturnsSteersInWrittenOrder(t *testing.T) {
	m, childID := startRunWithChild(t)
	m.steerCh = make(chan string, 1)
	m.childSteerCh = make(chan string, 1)
	focusSession(t, m, childID)
	submit(m, "first")
	focusSession(t, m, "main")
	submit(m, "second")
	submit(m, "third")
	m.cancelRun()
	if got, want := m.editor.Value(), "first\nsecond\nthird"; got != want {
		t.Errorf("editor = %q, want %q", got, want)
	}
}
