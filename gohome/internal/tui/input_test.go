package tui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
)

func startRun(t *testing.T) *Model {
	t.Helper()
	m := sizedModel(80, 24)
	typeRunes(m, "go")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !m.runActive() {
		t.Fatal("setup: run not active")
	}
	return m
}

func TestEscClosesFilePopupWithoutCancel(t *testing.T) {
	m := startRun(t)
	m.fileSearch.visible = true

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})

	if m.fileSearch.visible {
		t.Error("popup still open after Esc")
	}
	if m.run != runRunning {
		t.Error("Esc on the popup cancelled the run")
	}
	if !m.lastEsc.IsZero() {
		t.Error("popup Esc counted as the first press")
	}
}

func TestDoubleEscCancelsRun(t *testing.T) {
	m := startRun(t)

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.run != runRunning {
		t.Fatal("single Esc cancelled the run")
	}
	if m.statusText() != "Press Esc again to cancel" {
		t.Errorf("statusMsg = %q", m.statusText())
	}

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.run == runRunning {
		t.Error("second Esc within the window did not cancel")
	}
}

func TestSlowEscPressesDoNotCancel(t *testing.T) {
	m := startRun(t)

	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})
	m.lastEsc = m.now().Add(-600 * time.Millisecond)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEsc})

	if m.run != runRunning {
		t.Error("Esc presses 600ms apart cancelled the run")
	}
	if m.statusText() != "Press Esc again to cancel" {
		t.Errorf("statusMsg = %q", m.statusText())
	}
}

func TestSpinnerHintMentionsDoubleEsc(t *testing.T) {
	s := NewSpinner()
	s.Start("Working...")
	if got := StripAnsi(s.Render(80)[0]); !strings.Contains(got, "(Esc Esc to cancel)") {
		t.Errorf("hint missing in %q", got)
	}
}

func TestUnknownSlashInputIsSentAsMessage(t *testing.T) {
	m := sizedModel(80, 24)
	typeRunes(m, "/usr/bin/python3 crashes, why?")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.run != runRunning {
		t.Fatal("message was not sent")
	}
	tl := m.mainSession().Timeline
	if last := tl[len(tl)-1]; last.Kind != KindUser || last.Text != "/usr/bin/python3 crashes, why?" {
		t.Errorf("last entry = %+v", last)
	}
}

func TestDownToLastEntryResumesAutoScroll(t *testing.T) {
	m := sizedModel(80, 24)
	for i := 0; i < 5; i++ {
		m.AddTimelineEntry("main", TimelineEntry{Kind: KindNotice, Text: "n"})
	}
	m.cursor = 4
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyUp})
	m.chat.DisableAutoScroll(m.winW)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})

	if m.cursor != len(m.mainSession().Timeline)-1 {
		t.Fatalf("cursor = %d, want last entry", m.cursor)
	}
	if !m.chat.autoScroll {
		t.Error("auto-scroll not re-enabled at the last entry")
	}
}

func TestPromptHistoryRecall(t *testing.T) {
	m := sizedModel(80, 24)
	for _, s := range []string{"first", "second"} {
		typeRunes(m, s)
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		m.endRun()
	}

	m.editor.HandleInput(tea.KeyPressMsg{Code: tea.KeyUp})
	if got := m.editor.Value(); got != "second" {
		t.Errorf("first Up = %q, want second", got)
	}
	m.editor.HandleInput(tea.KeyPressMsg{Code: tea.KeyUp})
	if got := m.editor.Value(); got != "first" {
		t.Errorf("second Up = %q, want first", got)
	}
}

func TestUpOnDraftKeepsCursor(t *testing.T) {
	e := NewEditor(80, 24)
	e.history.Add("old")
	e.SetValue("draft")
	line, col := e.cursorLine, e.cursorCol

	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyUp})

	if e.Value() != "draft" || e.cursorLine != line || e.cursorCol != col {
		t.Errorf("value=%q cursor=(%d,%d), want draft at (%d,%d)", e.Value(), e.cursorLine, e.cursorCol, line, col)
	}
}

func TestHistoryPrevWithoutBrowsingReturnsDraft(t *testing.T) {
	h := NewHistory(10)
	h.Add("a")
	h.draft = "d"
	if got := h.Prev(); got != "d" {
		t.Errorf("Prev = %q, want draft", got)
	}
}

func TestCancelWhenIdle(t *testing.T) {
	m := sizedModel(80, 24)
	before := len(m.mainSession().Timeline)
	typeRunes(m, "/cancel")
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})

	if m.statusText() != "Nothing to cancel" {
		t.Errorf("statusMsg = %q", m.statusText())
	}
	if n := len(m.mainSession().Timeline); n != before {
		t.Errorf("timeline grew from %d to %d", before, n)
	}
}

func TestCtrlPCtrlNPromptHistory(t *testing.T) {
	m := sizedModel(80, 24)
	for _, s := range []string{"first", "second"} {
		typeRunes(m, s)
		pressKey(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		m.endRun()
	}
	typeRunes(m, "draft")

	want := []string{"second", "first"}
	for i, w := range want {
		pressKey(m, tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
		if got := m.editor.Value(); got != w {
			t.Errorf("Ctrl+P #%d = %q, want %q", i+1, got, w)
		}
	}
	pressKey(m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "second" {
		t.Errorf("Ctrl+N = %q, want second", got)
	}
	pressKey(m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "draft" {
		t.Errorf("Ctrl+N past newest = %q, want draft", got)
	}
}

func TestDownResumesAutoScrollWithTrailingEmptyEntry(t *testing.T) {
	m := sizedModel(80, 24)
	for i := 0; i < 5; i++ {
		m.AddTimelineEntry("main", TimelineEntry{Kind: KindNotice, Text: "n"})
	}
	m.AddTimelineEntry("main", TimelineEntry{Kind: KindAssistant, Text: ""})
	m.cursor = 3
	m.chat.DisableAutoScroll(m.winW)
	pressKey(m, tea.KeyPressMsg{Code: tea.KeyDown})

	if m.cursor != 4 {
		t.Fatalf("cursor = %d, want 4 (last entry that draws)", m.cursor)
	}
	if !m.chat.autoScroll {
		t.Errorf("auto-scroll not re-enabled, cursor = %d", m.cursor)
	}
}

func TestDoublePressUsesTheModelClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		clock := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
		for _, c := range []struct {
			pause time.Duration
			done  bool
		}{{400 * time.Millisecond, true}, {600 * time.Millisecond, false}} {
			m := sizedModel(80, 24)
			m.now = func() time.Time { return clock }
			m.StartRunForTest()
			pressKey(m, escKey)
			clock = clock.Add(c.pause)
			pressKey(m, escKey)
			if got := m.run == runStopping; got != c.done {
				t.Errorf("Esc after %s: cancelled = %v, want %v", c.pause, got, c.done)
			}
	
			m = sizedModel(80, 24)
			m.now = func() time.Time { return clock }
			m.Update(ctrlCKey)
			clock = clock.Add(c.pause)
			if _, cmd := m.Update(ctrlCKey); isQuit(cmd) != c.done {
				t.Errorf("Ctrl+C after %s: quit = %v, want %v", c.pause, isQuit(cmd), c.done)
			}
		}
	})
}
