package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func windowSizeMsg(w, h int) tea.WindowSizeMsg {
	return tea.WindowSizeMsg{Width: w, Height: h}
}

func ctrlDMsg() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
}

func TestPendingMessages_RenderWithMessages(t *testing.T) {
	msgs := []string{"fix the tests", "update the README"}
	lines := renderPending(80, "", msgs)
	joined := StripAnsi(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "Queued:") {
		t.Errorf("header missing: %q", joined)
	}
	if !strings.Contains(joined, "[1]") {
		t.Errorf("[1] marker missing: %q", joined)
	}
	if !strings.Contains(joined, "fix the tests") {
		t.Errorf("first message missing: %q", joined)
	}
	if !strings.Contains(joined, "[2]") {
		t.Errorf("[2] marker missing: %q", joined)
	}
	if !strings.Contains(joined, "update the README") {
		t.Errorf("second message missing: %q", joined)
	}
}

func TestPendingMessages_CtrlD_PopsLast(t *testing.T) {
	m := New(nil, "")
	m.Update(windowSizeMsg(80, 24))

	m.SetPendingMessages([]string{"msg1", "msg2", "msg3"})

	m.Update(ctrlDMsg())

	got := m.queuedTexts()
	if len(got) != 2 {
		t.Fatalf("expected 2 pending, got %d", len(got))
	}
	if got[1] != "msg2" {
		t.Errorf("expected msg2 as last, got %q", got[1])
	}
}

func TestPendingMessages_TruncatesLongMessages(t *testing.T) {
	long := strings.Repeat("x", 200)
	msgs := []string{long}
	lines := renderPending(80, "", msgs)
	for _, l := range lines {
		if VisualWidth(StripAnsi(l)) > 80 {
			t.Errorf("line exceeds width: %d cols", VisualWidth(StripAnsi(l)))
		}
	}
}
