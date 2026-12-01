package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func withTrueColor(t *testing.T) {
	t.Helper()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
}

var testBand = lipgloss.NewStyle().Background(lipgloss.Color("237"))

func TestFillBackground_PadsToWidth(t *testing.T) {
	withTrueColor(t)
	if got := StripAnsi(fillBackground("ab", 6, testBand)); got != "ab    " {
		t.Errorf("got %q", got)
	}
}

func TestFillBackground_ReappliesAfterReset(t *testing.T) {
	withTrueColor(t)
	seq, _, _ := strings.Cut(testBand.Render("x"), "x")
	got := fillBackground("a\x1b[0mb", 6, testBand)
	if !strings.Contains(got, "\x1b[0m"+seq+"b") {
		t.Errorf("background not re-applied after reset: %q", got)
	}
}

func TestFillBackground_WideChars(t *testing.T) {
	withTrueColor(t)
	if got := VisualWidth(StripAnsi(fillBackground("你好", 6, testBand))); got != 6 {
		t.Errorf("width = %d, want 6", got)
	}
}

func TestFillBackground_NoPadInAscii(t *testing.T) {
	if got := fillBackground("ab", 6, testBand); got != "ab" {
		t.Errorf("got %q", got)
	}
}

func TestFillBackground_TooWide(t *testing.T) {
	withTrueColor(t)
	if got := StripAnsi(fillBackground("abcdefgh", 4, testBand)); got != "abcdefgh" {
		t.Errorf("got %q", got)
	}
}
