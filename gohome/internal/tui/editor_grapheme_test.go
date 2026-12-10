package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

const (
	testFamily = "\U0001F468\u200d\U0001F469\u200d\U0001F467"
	testThumbs = "\U0001F44D\U0001F3FD"
	testFlag   = "\U0001F1F8\U0001F1EC"
	testAcute  = "e\u0301"
)

func TestNextPrevGrapheme(t *testing.T) {
	line := "a" + testFamily + "b"
	for _, c := range [][2]int{{0, 1}, {1, 6}, {6, 7}, {7, 7}} {
		if got := nextGrapheme(line, c[0]); got != c[1] {
			t.Errorf("nextGrapheme(%d) = %d, want %d", c[0], got, c[1])
		}
	}
	for _, c := range [][2]int{{7, 6}, {6, 1}, {1, 0}, {0, 0}} {
		if got := prevGrapheme(line, c[0]); got != c[1] {
			t.Errorf("prevGrapheme(%d) = %d, want %d", c[0], got, c[1])
		}
	}
}

func TestEditorRightLeftByGrapheme(t *testing.T) {
	e := NewEditor(40, 24)
	e.SetValue("a" + testFamily + "b")
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyHome})
	for _, want := range []int{1, 6, 7} {
		e.HandleInput(tea.KeyPressMsg{Code: tea.KeyRight})
		if e.cursorCol != want {
			t.Fatalf("right: cursorCol = %d, want %d", e.cursorCol, want)
		}
	}
	for _, want := range []int{6, 1, 0} {
		e.HandleInput(tea.KeyPressMsg{Code: tea.KeyLeft})
		if e.cursorCol != want {
			t.Fatalf("left: cursorCol = %d, want %d", e.cursorCol, want)
		}
	}
}

func TestEditorBackspaceWholeGrapheme(t *testing.T) {
	for _, c := range [][2]string{{"x" + testThumbs, "x"}, {"caf" + testAcute, "caf"}} {
		e := NewEditor(40, 24)
		e.SetValue(c[0])
		e.HandleInput(tea.KeyPressMsg{Code: tea.KeyBackspace})
		if e.Value() != c[1] {
			t.Errorf("backspace on %q = %q, want %q", c[0], e.Value(), c[1])
		}
	}
}

func TestEditorDeleteWholeGrapheme(t *testing.T) {
	e := NewEditor(40, 24)
	e.SetValue(testFlag + "x")
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyHome})
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyDelete})
	if e.Value() != "x" {
		t.Errorf("delete = %q, want %q", e.Value(), "x")
	}
}

func TestEditorCombiningMarkTyped(t *testing.T) {
	e := NewEditor(40, 24)
	e.HandleInput(tuitest.Text("e"))
	e.HandleInput(tuitest.Text("\u0301"))
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyLeft})
	if e.cursorCol != 0 {
		t.Errorf("cursorCol = %d, want 0", e.cursorCol)
	}
}

func TestWrapLineKeepsGraphemesWhole(t *testing.T) {
	line := strings.Repeat(testFamily, 10)
	rows := wrapLine(line, 0, 5)
	runes := []rune(line)
	total := 0
	for _, r := range rows {
		if r.runeLen%5 != 0 || r.startCol%5 != 0 {
			t.Errorf("row splits a cluster: %+v", r)
		}
		if w := uniseg.StringWidth(string(runes[r.startCol : r.startCol+r.runeLen])); w > 5 {
			t.Errorf("row width %d > 5", w)
		}
		total += r.runeLen
	}
	if total != len(runes) {
		t.Errorf("rows cover %d runes, want %d", total, len(runes))
	}
}

func TestWrapNarrowWithEmojiAtBoundary(t *testing.T) {
	e := NewEditor(6, 24)
	e.SetValue("abcd" + testFamily + "ef")
	for _, l := range e.Render(6) {
		if strings.Contains(l, "\u200d") && !strings.Contains(l, testFamily) {
			t.Errorf("row splits family: %q", l)
		}
		if w := ansi.StringWidth(l); w > 6 {
			t.Errorf("row width %d > 6: %q", w, l)
		}
	}
}

func TestRenderCursorCoversWholeGrapheme(t *testing.T) {
	got := renderCursorInRow("a"+testFamily+"b", 1)
	want := "a\x1b[7m" + testFamily + "\x1b[0m" + "b"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUpDownLandOnGraphemeBoundary(t *testing.T) {
	e := NewEditor(7, 24)
	e.SetValue(strings.Repeat(testFamily, 6))
	e.Render(7) // wrap width 6: three clusters per row
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyHome})
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyDown})
	if e.cursorCol != 15 {
		t.Fatalf("after Down cursorCol = %d, want 15", e.cursorCol)
	}
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyRight})
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyUp})
	if e.cursorCol%5 != 0 {
		t.Errorf("after Up cursorCol = %d, not a cluster boundary", e.cursorCol)
	}
}

func TestInsertJoinerKeepsCursorOutsideCluster(t *testing.T) {
	e := NewEditor(40, 24)
	e.SetValue("\U0001F468\U0001F469")
	e.cursorLine, e.cursorCol = 0, 2
	e.HandleInput(tea.KeyPressMsg{Code: tea.KeyLeft})
	if e.cursorCol != 1 {
		t.Fatalf("cursorCol after Left = %d, want 1", e.cursorCol)
	}
	e.InsertText("\u200d")

	if got := e.Value(); got != "\U0001F468\u200d\U0001F469" {
		t.Fatalf("value = %q", got)
	}
	if e.cursorCol != 3 {
		t.Errorf("cursorCol = %d, want 3 (end of the joined cluster)", e.cursorCol)
	}
}

func TestInsertTextJoinerKeepsCursorOutsideCluster(t *testing.T) {
	e := NewEditor(40, 24)
	e.SetValue("\U0001F468\U0001F469")
	e.cursorLine, e.cursorCol = 0, 1
	e.InsertText("\u200d")

	if e.cursorCol != 3 {
		t.Errorf("cursorCol = %d, want 3", e.cursorCol)
	}
}
