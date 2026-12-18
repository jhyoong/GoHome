package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// cursorOnTool puts the timeline cursor on the main tool entry toolUseID.
func cursorOnTool(t *testing.T, m *Model, toolUseID string) {
	t.Helper()
	for i, e := range m.sessions[m.focused].Timeline {
		if e.Kind == KindTool && e.ToolUseID == toolUseID {
			m.cursor = i
			m.rebuildViewport()
			return
		}
	}
	t.Fatalf("no tool entry %s in %s", toolUseID, m.focused)
}

func TestEnterOpensChild(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")

	cursorOnTool(t, m, "t1")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.focused != "main-sub-1" {
		t.Fatalf("focused = %q, want main-sub-1", m.focused)
	}
	if m.editor.Value() != "" {
		t.Errorf("editor = %q, want empty", m.editor.Value())
	}
}

func TestEnterOnSubagentWithoutChild(t *testing.T) {
	m := startThreeSubagentCalls(t)
	cursorOnTool(t, m, "t2")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.focused != "main" {
		t.Fatalf("focused = %q, want main", m.focused)
	}
	if got := m.StatusMsg(); got != "This subagent has not started yet" {
		t.Errorf("status = %q, want %q", got, "This subagent has not started yet")
	}
	for _, e := range m.sessions["main"].Timeline {
		if e.ToolUseID == "t2" && e.Expanded {
			t.Error("Enter expanded the subagent entry")
		}
	}
}

func TestLeftGoesBack(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")
	cursorOnTool(t, m, "t1")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.focused != "main-sub-1" {
		t.Fatalf("focused = %q, want main-sub-1", m.focused)
	}

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.focused != "main" {
		t.Fatalf("after Left focused = %q, want main", m.focused)
	}

	// Left in the main view does nothing.
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.focused != "main" {
		t.Fatalf("Left in main moved focus to %q", m.focused)
	}

	// With text in the editor, Left moves the editor cursor.
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.focused != "main-sub-1" {
		t.Fatalf("focused = %q, want main-sub-1", m.focused)
	}
	typeRunes(m, "ab")
	col := m.editor.cursorCol
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.focused != "main-sub-1" {
		t.Errorf("Left with text moved focus to %q", m.focused)
	}
	if m.editor.cursorCol != col-1 {
		t.Errorf("editor cursor col = %d, want %d", m.editor.cursorCol, col-1)
	}
}

// TestLeftGoesBackToMainWithoutParent checks the fallback when a child has
// no recorded parent.
func TestLeftGoesBackToMainWithoutParent(t *testing.T) {
	m := sizedModel(80, 24)
	m.AddTimelineEntry("orphan", TimelineEntry{Kind: KindNotice, Text: "x"})
	m.setFocus("orphan")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.focused != "main" {
		t.Errorf("focused = %q, want main", m.focused)
	}
}

func TestEscInChildDoesNotNavigate(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")
	cursorOnTool(t, m, "t1")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.focused != "main-sub-1" {
		t.Fatalf("focused = %q, want main-sub-1", m.focused)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.focused != "main-sub-1" {
		t.Errorf("Esc moved focus to %q", m.focused)
	}
	if got := m.StatusMsg(); got != "Press Esc again to cancel" {
		t.Errorf("status = %q, want %q", got, "Press Esc again to cancel")
	}
}

// longView builds a main view and a child view, each longer than the screen.
func longView(t *testing.T, w, h int) *Model {
	t.Helper()
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	for i := 0; i < 40; i++ {
		m.AddTimelineEntry("main", TimelineEntry{Kind: KindUser,
			Text: fmt.Sprintf("main entry %d %s", i, strings.Repeat("word ", 20))})
		m.AddTimelineEntry("main-sub-1", TimelineEntry{Kind: KindUser,
			Text: fmt.Sprintf("child entry %d %s", i, strings.Repeat("word ", 20))})
	}
	m.childToParent["main-sub-1"] = "main"
	m.cursor = len(m.sessions["main"].Timeline) - 1
	m.rebuildViewport()
	m.View()
	return m
}

func TestViewsKeepOwnPosition(t *testing.T) {
	m := longView(t, 80, 24)

	for i := 0; i < 3; i++ {
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	m.View()
	mainScroll, mainCursor := m.chat.ScrollState(), m.cursor
	if mainScroll.Auto {
		t.Fatal("main view still follows the bottom after PgUp")
	}

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	if m.focused != "main-sub-1" {
		t.Fatalf("focused = %q, want main-sub-1", m.focused)
	}
	m.View()
	if !m.chat.ScrollState().Auto {
		t.Error("a view never focused before should follow the bottom")
	}
	if want := len(m.sessions["main-sub-1"].Timeline) - 1; m.cursor != want {
		t.Errorf("child cursor = %d, want last entry %d", m.cursor, want)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	m.View()
	childScroll, childCursor := m.chat.ScrollState(), m.cursor

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.focused != "main" {
		t.Fatalf("focused = %q, want main", m.focused)
	}
	m.View()
	if got := m.chat.ScrollState(); got != mainScroll {
		t.Errorf("main scroll = %+v, want %+v", got, mainScroll)
	}
	if m.cursor != mainCursor {
		t.Errorf("main cursor = %d, want %d", m.cursor, mainCursor)
	}

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	m.View()
	if got := m.chat.ScrollState(); got != childScroll {
		t.Errorf("child scroll = %+v, want %+v", got, childScroll)
	}
	if m.cursor != childCursor {
		t.Errorf("child cursor = %d, want %d", m.cursor, childCursor)
	}
}

func TestRestoreAfterResizeElsewhere(t *testing.T) {
	m := longView(t, 120, 30)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	m.View()
	saved := m.chat.ScrollState()
	if saved.Auto {
		t.Fatal("main view still follows the bottom after PgUp")
	}

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	m.View()
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	m.View()
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.focused != "main" {
		t.Fatalf("focused = %q, want main", m.focused)
	}
	m.View()

	got := m.chat.ScrollState()
	if got.Auto || got.Entry != saved.Entry {
		t.Errorf("top entry after resize = %+v, want entry %d", got, saved.Entry)
	}
	total := m.chat.countLines(60)
	if top := m.chat.scrollTop; top < 0 || top > total-m.chat.maxHeight {
		t.Errorf("scrollTop %d out of bounds (total %d, height %d)", top, total, m.chat.maxHeight)
	}
}

func TestStatusBarNavigationHints(t *testing.T) {
	m := startThreeSubagentCalls(t)
	startChild(m, "main-sub-1", "t1")
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})

	cursorOnTool(t, m, "t1")
	if bar := m.statusBar(); !strings.Contains(bar, "enter to open") {
		t.Errorf("status bar on a linked subagent line lacks the open hint: %q", bar)
	}
	cursorOnTool(t, m, "t2")
	if bar := m.statusBar(); strings.Contains(bar, "enter to open") {
		t.Errorf("status bar on an unstarted subagent shows the open hint: %q", bar)
	}

	cursorOnTool(t, m, "t1")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if bar := m.statusBar(); !strings.Contains(bar, "← back") {
		t.Errorf("child view status bar lacks the back hint: %q", bar)
	}

	// Joined with the scroll position.
	m.chat.DisableAutoScroll(m.winW)
	if bar := m.statusBar(); !strings.Contains(bar, " · ← back") || !strings.Contains(bar, "Ln ") {
		t.Errorf("status bar does not join Ln and the back hint: %q", bar)
	}

	// The mouse hint wins.
	m.mouseHintUntil = m.now().Add(time.Minute)
	if bar := m.statusBar(); strings.Contains(bar, "← back") {
		t.Errorf("mouse hint did not win: %q", bar)
	}
}

// TestEnterOnSkippedSubagent checks the message for a subagent call that
// ended without starting.
func TestEnterOnSkippedSubagent(t *testing.T) {
	m := startThreeSubagentCalls(t)
	for i := range m.sessions["main"].Timeline {
		e := &m.sessions["main"].Timeline[i]
		if e.ToolUseID == "t2" {
			e.Status = "error"
			e.ToolResult = "Tool call denied by user."
		}
	}
	cursorOnTool(t, m, "t2")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := m.StatusMsg(); got != "This subagent did not start" {
		t.Errorf("status = %q, want %q", got, "This subagent did not start")
	}
}

// macOS keeps Ctrl+Left/Right for Spaces, so Ctrl+Shift+Left/Right also
// switch views.
func TestCtrlShiftArrowsSwitchViews(t *testing.T) {
	m := longView(t, 80, 24)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl | tea.ModShift})
	if m.focused != "main-sub-1" {
		t.Fatalf("after Ctrl+Shift+Right focused = %q, want main-sub-1", m.focused)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModCtrl | tea.ModShift})
	if m.focused != "main" {
		t.Fatalf("after Ctrl+Shift+Left focused = %q, want main", m.focused)
	}
}

// A tall reply with auto-scroll on: one Up press moves the view one line up
// from the bottom, not to the top of the reply.
func TestUpOnTallEntryScrollsOneLine(t *testing.T) {
	m := New(nil, "main")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	var b strings.Builder
	for i := 0; i < 119; i++ {
		fmt.Fprintf(&b, "line %d\n\n", i)
	}
	m.AddTimelineEntry("main", TimelineEntry{Kind: KindAssistant, Text: b.String()})
	m.cursor = 0
	m.rebuildViewport()
	m.View()
	total := m.chat.countLines(m.winW)
	if total <= m.chat.maxHeight {
		t.Fatalf("reply too short: %d lines", total)
	}
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	want := total - m.chat.maxHeight - 1
	if got := m.chat.scrollTop; got != want {
		t.Errorf("scrollTop after one Up = %d, want %d", got, want)
	}
}
