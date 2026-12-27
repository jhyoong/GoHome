package tui

import (
	"strings"
	"testing"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

func startStreaming(t *testing.T) *Model {
	t.Helper()
	m := sizedModel(80, 24)
	m.steerCh = make(chan string, 1)
	submit(m, "do the task")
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

func TestSteerStaysPendingWhileStreaming(t *testing.T) {
	m := startStreaming(t)
	submit(m, "also run go vet")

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
	if m.statusText() != "" {
		t.Errorf("statusMsg = %q after delivery, want cleared", m.statusText())
	}
	if out := StripAnsi(m.View().Content); strings.Contains(out, "Pending:") {
		t.Errorf("view still shows Pending after delivery:\n%s", out)
	}
}

func TestDenyStopRestoresUnreadSteer(t *testing.T) {
	m, childID := startRunWithChild(t)
	m.steerCh = make(chan string, 1)
	m.childSteerCh = make(chan string, 1)
	submit(m, "for main")
	focusSession(t, m, childID)
	submit(m, "for the child")

	for _, kind := range []agent.EventKind{agent.EventToolDenied, agent.EventRunDone, agent.EventSessionEnded} {
		sendEvent(m, childID, kind)
	}
	if got := m.editor.Value(); got != "for the child" {
		t.Errorf("editor = %q, want the message of the subagent", got)
	}
	if got := m.sessions["main"].PendingSteer; got != "for main" {
		t.Errorf("main PendingSteer = %q, want it kept", got)
	}
	requireEmpty(t, m.childSteerCh)

	sendEvent(m, "main", agent.EventToolDenied)
	sendEvent(m, "main", agent.EventRunDone)
	if got, want := m.editor.Value(), "for main\nfor the child"; got != want {
		t.Errorf("editor = %q, want %q", got, want)
	}
	requireEmpty(t, m.steerCh)
	if got := m.sessions["main"].PendingSteer + m.sessions[childID].PendingSteer; got != "" {
		t.Errorf("PendingSteer = %q after both ends", got)
	}
}

func deliverSteer(m *Model, sessionID, text string) {
	m.Update(AgentEventMsg{SessionID: sessionID, Ev: agent.Event{Kind: agent.EventSteerDelivered, SteerText: text}})
}

func TestCancelLeavesASteerTheAgentTook(t *testing.T) {
	m := startStreaming(t)
	submit(m, "steer")
	<-m.steerCh
	submit(m, "queued")

	m.cancelRun()

	if got := m.editor.Value(); got != "queued" {
		t.Errorf("editor = %q, want only the message that was not taken", got)
	}
	deliverSteer(m, "main", "steer")
	runDone(m)
	if got := m.editor.Value(); got != "queued" {
		t.Errorf("editor = %q after the end, want it unchanged", got)
	}
	if n := countEntries(m, "steer"); n != 1 {
		t.Errorf("%d entries with the steer, want 1", n)
	}
}

func TestTakenSteerNeverDeliveredComesBack(t *testing.T) {
	m := startStreaming(t)
	submit(m, "steer")
	<-m.steerCh
	m.cancelRun()
	runDone(m)
	if got := m.editor.Value(); got != "steer" {
		t.Errorf("editor = %q, want the message the model never got", got)
	}
}
