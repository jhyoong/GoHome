package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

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
