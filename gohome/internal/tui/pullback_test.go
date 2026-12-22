package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

var escKey = tea.KeyPressMsg{Code: tea.KeyEscape}

// requireEmpty checks that no message waits on ch.
func requireEmpty(t *testing.T, ch chan string) {
	t.Helper()
	select {
	case got := <-ch:
		t.Errorf("steer %q left in the channel", got)
	default:
	}
}

// TestEscPullsBackPendingAndQueued checks that one Esc during a run puts
// every unsent message into the editor, ahead of the draft, and leaves the
// run alone.
func TestEscPullsBackPendingAndQueued(t *testing.T) {
	m := startStreaming(t)
	main := m.sessions["main"]
	submit(m, "a")
	submit(m, "b")
	submit(m, "c")
	typeRunes(m, "draft")

	pressKey(m, escKey)

	if got, want := m.editor.Value(), "a\nb\nc\ndraft"; got != want {
		t.Errorf("editor = %q, want %q", got, want)
	}
	if main.PendingSteer != "" || len(m.pendingMessages) != 0 {
		t.Errorf("left over: steer %q, queue %v", main.PendingSteer, m.pendingMessages)
	}
	requireEmpty(t, m.steerCh)
	if !main.InFlight {
		t.Error("the run was cancelled")
	}
	if m.statusMsg != unsentBackMsg {
		t.Errorf("statusMsg = %q, want %q", m.statusMsg, unsentBackMsg)
	}
	if out := StripAnsi(m.View().Content); strings.Contains(out, "Pending:") || strings.Contains(out, "Queued:") {
		t.Errorf("view still lists unsent messages:\n%s", out)
	}
	if !m.lastEsc.IsZero() {
		t.Error("the pull back counts as the first Esc of a cancel")
	}
}

// TestEscAfterPullBackArmsCancel checks that Esc Esc does not cancel when the
// first Esc pulled messages back: it takes one more.
func TestEscAfterPullBackArmsCancel(t *testing.T) {
	m := startStreaming(t)
	submit(m, "a")

	pressKey(m, escKey)
	pressKey(m, escKey)
	if !m.sessions["main"].InFlight {
		t.Fatal("the second Esc cancelled the run")
	}
	if m.statusMsg != "Press Esc again to cancel" {
		t.Errorf("statusMsg = %q", m.statusMsg)
	}

	pressKey(m, escKey)
	if m.sessions["main"].InFlight {
		t.Error("the third Esc did not cancel the run")
	}
}

// TestEscSteerAlreadyTaken checks that a message the agent already read stays
// pending (it shows in the chat soon) while the queued ones come back.
func TestEscSteerAlreadyTaken(t *testing.T) {
	m := startStreaming(t)
	submit(m, "a")
	<-m.steerCh // the agent took it
	submit(m, "b")

	pressKey(m, escKey)

	if got := m.editor.Value(); got != "b" {
		t.Errorf("editor = %q, want %q", got, "b")
	}
	if got := m.sessions["main"].PendingSteer; got != "a" {
		t.Errorf("PendingSteer = %q, want %q", got, "a")
	}
	if m.statusMsg != unsentBackSteerTakenMsg {
		t.Errorf("statusMsg = %q, want %q", m.statusMsg, unsentBackSteerTakenMsg)
	}
}

// TestEscSteerTakenNothingElse checks that Esc still starts a cancel when
// nothing can be pulled back.
func TestEscSteerTakenNothingElse(t *testing.T) {
	m := startStreaming(t)
	submit(m, "a")
	<-m.steerCh // the agent took it
	typeRunes(m, "draft")

	pressKey(m, escKey)

	if got := m.editor.Value(); got != "draft" {
		t.Errorf("editor = %q, want it unchanged", got)
	}
	if got := m.sessions["main"].PendingSteer; got != "a" {
		t.Errorf("PendingSteer = %q, want %q", got, "a")
	}
	if m.statusMsg != "Press Esc again to cancel" {
		t.Errorf("statusMsg = %q", m.statusMsg)
	}
}

// TestEscPullsBackChildSteer checks that Esc in a subagent view takes that
// subagent's pending message.
func TestEscPullsBackChildSteer(t *testing.T) {
	m, childID := startRunWithChild(t)
	m.steerCh = make(chan string, 1)
	m.childSteerCh = make(chan string, 1)
	focusSession(t, m, childID)
	submit(m, "hello child")

	pressKey(m, escKey)

	if got := m.editor.Value(); got != "hello child" {
		t.Errorf("editor = %q, want %q", got, "hello child")
	}
	if got := m.sessions[childID].PendingSteer; got != "" {
		t.Errorf("PendingSteer = %q, want empty", got)
	}
	requireEmpty(t, m.childSteerCh)
}
