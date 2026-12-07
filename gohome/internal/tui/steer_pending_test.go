package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// startStreaming submits a prompt on the main session, gives the model a
// steer channel and streams the first part of a reply.
func startStreaming(t *testing.T) *Model {
	t.Helper()
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.steerCh = make(chan string, 1)
	typeRunes(m, "do the task")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventTokenDelta, SessionID: "main", TextDelta: "part one",
	}})
	return m
}

func lastEntry(t *testing.T, sv *SessionView) TimelineEntry {
	t.Helper()
	if len(sv.Timeline) == 0 {
		t.Fatal("empty timeline")
	}
	return sv.Timeline[len(sv.Timeline)-1]
}

// TestSteerStaysPendingWhileStreaming checks that a message sent during a
// reply does not split the reply: it shows as pending below the chat and
// joins the timeline only when the agent reports it delivered.
func TestSteerStaysPendingWhileStreaming(t *testing.T) {
	m := startStreaming(t)
	typeRunes(m, "also run go vet")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	select {
	case got := <-m.steerCh:
		if got != "also run go vet" {
			t.Errorf("steer = %q", got)
		}
	default:
		t.Fatal("nothing sent on the steer channel")
	}
	main := m.sessions["main"]
	if main.PendingSteer != "also run go vet" {
		t.Errorf("PendingSteer = %q", main.PendingSteer)
	}
	if out := StripAnsi(m.View().Content); !strings.Contains(out, "Pending:") || !strings.Contains(out, "also run go vet") {
		t.Errorf("view does not show the pending message:\n%s", out)
	}

	// The rest of the reply joins the same assistant entry.
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventTokenDelta, SessionID: "main", TextDelta: " part two",
	}})
	if e := lastEntry(t, main); e.Kind != KindAssistant || e.Text != "part one part two" {
		t.Errorf("last entry = %+v, want one assistant entry with the whole reply", e)
	}

	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{Kind: agent.EventTurnDone, SessionID: "main"}})
	m.Update(AgentEventMsg{SessionID: "main", Ev: agent.Event{
		Kind: agent.EventSteerDelivered, SessionID: "main", SteerText: "also run go vet",
	}})
	if e := lastEntry(t, main); e.Kind != KindUser || e.Text != "also run go vet" {
		t.Errorf("last entry = %+v, want the delivered message", e)
	}
	if main.PendingSteer != "" {
		t.Errorf("PendingSteer = %q after delivery", main.PendingSteer)
	}
	if m.statusMsg != "" {
		t.Errorf("statusMsg = %q after delivery, want cleared", m.statusMsg)
	}
	if out := StripAnsi(m.View().Content); strings.Contains(out, "Pending:") {
		t.Errorf("view still shows Pending after delivery:\n%s", out)
	}
}

// TestCancelRestoresUnsentMessages checks that cancel puts the pending steer
// and the queued messages back into the editor, ahead of any draft.
func TestCancelRestoresUnsentMessages(t *testing.T) {
	m := startStreaming(t)
	typeRunes(m, "steer one")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	typeRunes(m, "queued two")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	typeRunes(m, "draft")

	m.cancelRun()

	if got, want := m.editor.Value(), "steer one\nqueued two\ndraft"; got != want {
		t.Errorf("editor = %q, want %q", got, want)
	}
	if m.sessions["main"].PendingSteer != "" || len(m.pendingMessages) != 0 {
		t.Errorf("pending not cleared: steer %q, queue %v", m.sessions["main"].PendingSteer, m.pendingMessages)
	}
	select {
	case got := <-m.steerCh:
		t.Errorf("steer %q left in the channel", got)
	default:
	}
}

// TestRunDoneRestoresUnreadSteer checks that a run that ends before the
// agent read the message (for example on an error) gives it back.
func TestRunDoneRestoresUnreadSteer(t *testing.T) {
	m := startStreaming(t)
	typeRunes(m, "steer one")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	sendEvent(m, "main", agent.EventRunDone)

	if got := m.editor.Value(); got != "steer one" {
		t.Errorf("editor = %q, want the unread message", got)
	}
	if m.sessions["main"].PendingSteer != "" {
		t.Errorf("PendingSteer = %q", m.sessions["main"].PendingSteer)
	}
	select {
	case got := <-m.steerCh:
		t.Errorf("steer %q left in the channel", got)
	default:
	}
}

// TestChildEndRestoresUnreadSteer checks that a subagent that finishes
// before reading the message gives it back through the editor.
func TestChildEndRestoresUnreadSteer(t *testing.T) {
	m, childID := startRunWithChild(t)
	m.childSteerCh = make(chan string, 1)
	focusSession(t, m, childID)
	typeRunes(m, "hello child")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	sendEvent(m, childID, agent.EventRunDone)
	sendEvent(m, childID, agent.EventSessionEnded)

	if got := m.editor.Value(); got != "hello child" {
		t.Errorf("editor = %q, want the unread message", got)
	}
	if m.sessions[childID].PendingSteer != "" {
		t.Errorf("PendingSteer = %q", m.sessions[childID].PendingSteer)
	}
}
