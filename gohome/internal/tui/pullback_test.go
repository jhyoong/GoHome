package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

var escKey = tea.KeyPressMsg{Code: tea.KeyEscape}

func requireEmpty(t *testing.T, ch chan string) {
	t.Helper()
	select {
	case got := <-ch:
		t.Errorf("steer %q left in the channel", got)
	default:
	}
}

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
		t.Errorf("left over: steer %q, queue %v", main.PendingSteer, m.queuedTexts())
	}
	requireEmpty(t, m.steerCh)
	if m.run != runRunning {
		t.Error("the run was cancelled")
	}
	if m.statusText() != unsentBackMsg {
		t.Errorf("statusMsg = %q, want %q", m.statusText(), unsentBackMsg)
	}
	if out := StripAnsi(m.View().Content); strings.Contains(out, "Pending:") || strings.Contains(out, "Queued:") {
		t.Errorf("view still lists unsent messages:\n%s", out)
	}
	if !m.lastEsc.IsZero() {
		t.Error("the pull back counts as the first Esc of a cancel")
	}
}

func TestEscAfterPullBackArmsCancel(t *testing.T) {
	m := startStreaming(t)
	submit(m, "a")

	pressKey(m, escKey)
	pressKey(m, escKey)
	if m.run != runRunning {
		t.Fatal("the second Esc cancelled the run")
	}
	if m.statusText() != "Press Esc again to cancel" {
		t.Errorf("statusMsg = %q", m.statusText())
	}

	pressKey(m, escKey)
	if m.run == runRunning {
		t.Error("the third Esc did not cancel the run")
	}
}

func TestEscSteerAlreadyTaken(t *testing.T) {
	m := startStreaming(t)
	submit(m, "a")
	<-m.steerCh
	submit(m, "b")

	pressKey(m, escKey)

	if got := m.editor.Value(); got != "b" {
		t.Errorf("editor = %q, want %q", got, "b")
	}
	if got := m.sessions["main"].PendingSteer; got != "a" {
		t.Errorf("PendingSteer = %q, want %q", got, "a")
	}
	if m.statusText() != unsentBackSteerTakenMsg {
		t.Errorf("statusMsg = %q, want %q", m.statusText(), unsentBackSteerTakenMsg)
	}
}

func TestEscSteerTakenNothingElse(t *testing.T) {
	m := startStreaming(t)
	submit(m, "a")
	<-m.steerCh
	typeRunes(m, "draft")

	pressKey(m, escKey)

	if got := m.editor.Value(); got != "draft" {
		t.Errorf("editor = %q, want it unchanged", got)
	}
	if got := m.sessions["main"].PendingSteer; got != "a" {
		t.Errorf("PendingSteer = %q, want %q", got, "a")
	}
	if m.statusText() != "Press Esc again to cancel" {
		t.Errorf("statusMsg = %q", m.statusText())
	}
}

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
