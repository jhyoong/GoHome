package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tui"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func TestHandleKeyMsg_DelegatesToActiveModal(t *testing.T) {
	m := newSized()
	m.OpenHelpOverlay()

	// Type a character while help is open — should NOT reach the editor.
	m = apply(m, tuitest.Text("x"))

	if !m.ShowHelp() {
		t.Fatal("expected help overlay to remain open")
	}

	// Esc closes the modal, falling through to normal mode.
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.ShowHelp() {
		t.Fatal("expected help overlay to close on Esc")
	}

	// Now typing reaches the editor — it should appear in View.
	m = apply(m, tuitest.Text("x"))
	view := m.View().Content
	if !strings.Contains(view, "x") {
		t.Fatal("expected 'x' in view after modal closed — key should reach editor")
	}
}

func TestShiftEnterInsertsNewline(t *testing.T) {
	m := newSized()
	m = apply(m, tuitest.Text("a"))
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	if got := m.EditorValue(); got != "a\n" {
		t.Fatalf("editor = %q, want %q", got, "a\n")
	}
	for _, e := range m.Sessions()[m.Focused()].Timeline {
		if e.Kind == tui.KindUser {
			t.Fatal("shift+enter must not submit")
		}
	}
}

func TestAltEnterStillInsertsNewline(t *testing.T) {
	m := newSized()
	m = apply(m, tuitest.Text("a"))
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	if got := m.EditorValue(); got != "a\n" {
		t.Fatalf("editor = %q, want %q", got, "a\n")
	}
}

func TestPlainEnterSubmits(t *testing.T) {
	m := newSized()
	m = apply(m, tuitest.Text("a"))
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := m.EditorValue(); got != "" {
		t.Fatalf("editor = %q, want empty", got)
	}
	found := false
	for _, e := range m.Sessions()[m.Focused()].Timeline {
		if e.Kind == tui.KindUser && e.Text == "a" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected a user entry")
	}
}

func TestCtrlHOpensHelpBackspaceDoesNot(t *testing.T) {
	m := newSized()
	m = apply(m, tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if !m.ShowHelp() {
		t.Fatal("ctrl+h should open help")
	}
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	m = apply(m, tuitest.Text("ab"))
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.ShowHelp() || m.EditorValue() != "a" {
		t.Fatalf("help=%v editor=%q", m.ShowHelp(), m.EditorValue())
	}
}
