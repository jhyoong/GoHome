package tui_test

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/tui/tuitest"
)

func TestHelpOverlay_CtrlH_Opens(t *testing.T) {
	m := apply(newSized(), tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	requireView(t, m, "Keyboard shortcuts")
	requireView(t, m, "Ctrl+H")
}

func TestHelpOverlay_Esc_Closes(t *testing.T) {
	m := newSized()
	m.OpenHelpOverlay()

	if !m.ShowHelp() {
		t.Fatal("expected ShowHelp to be true after OpenHelpOverlay")
	}

	m = apply(m, tea.KeyPressMsg{Code: tea.KeyEsc})

	if m.ShowHelp() {
		t.Fatal("expected ShowHelp to be false after Esc")
	}
}

func TestHelpOverlay_BlocksOtherKeys(t *testing.T) {
	m := newSized()
	m.OpenHelpOverlay()

	m = apply(m, tuitest.Text("hello"))

	if !m.ShowHelp() {
		t.Fatal("expected help overlay to remain open after non-Esc keys")
	}
}

func TestHelpOverlay_Scroll(t *testing.T) {
	for _, c := range []struct {
		name     string
		height   int
		keys     []rune
		top, end bool
	}{
		{"all fits", 80, nil, true, true},
		{"opened", 10, nil, true, false},
		{"down", 10, []rune{tea.KeyDown}, false, false},
		{"down, up", 10, []rune{tea.KeyDown, tea.KeyDown, tea.KeyUp, tea.KeyUp}, true, false},
		{"page down", 10, []rune{tea.KeyPgDown}, false, false},
		{"page down, page up", 10, []rune{tea.KeyPgDown, tea.KeyPgUp}, true, false},
		{"to the end", 10, slices.Repeat([]rune{tea.KeyPgDown}, 40), false, true},
	} {
		m := sizedModel(80, c.height)
		m.OpenHelpOverlay()
		m.View()
		for _, k := range c.keys {
			m = apply(m, tea.KeyPressMsg{Code: k})
		}
		view := plainView(m)
		if strings.Contains(view, "Keyboard shortcuts") != c.top || strings.Contains(view, "--END--") != c.end {
			t.Errorf("%s: want top %v and end %v:\n%s", c.name, c.top, c.end, view)
		}
	}
}
