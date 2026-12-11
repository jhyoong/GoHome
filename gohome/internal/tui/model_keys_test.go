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
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyF1})
	if m.ShowHelp() {
		t.Fatal("F1 should not open help")
	}
}

// Timeline: user "hi", assistant "" (draws no lines), tool "shell".
func cursorTestModel(withTool bool) *tui.Model {
	m := newSized()
	m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindUser, Text: "hi"})
	m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindAssistant, Text: ""})
	if withTool {
		m.AddTimelineEntry("main", tui.TimelineEntry{Kind: tui.KindTool, ToolName: "shell"})
	}
	return m
}

func TestTimelineCursorSkipsEmptyEntries(t *testing.T) {
	m := cursorTestModel(true)
	m.SetCursor(2)
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyUp})
	if got := m.Cursor(); got != 0 {
		t.Fatalf("after Up cursor = %d, want 0", got)
	}
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if got := m.Cursor(); got != 2 {
		t.Fatalf("after Down cursor = %d, want 2", got)
	}
}

func TestTimelineCursorStaysWhenOnlyEmptyEntriesAhead(t *testing.T) {
	m := cursorTestModel(false)
	m.SetCursor(0)
	m = apply(m, tea.KeyPressMsg{Code: tea.KeyDown})
	if got := m.Cursor(); got != 0 {
		t.Fatalf("after Down cursor = %d, want 0", got)
	}
}
