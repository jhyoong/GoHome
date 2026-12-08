package tuitest

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestTextOneRune(t *testing.T) {
	got := Text("a")
	if want := (tea.KeyPressMsg{Code: 'a', Text: "a"}); got != want {
		t.Fatalf("Text(\"a\") = %#v, want %#v", got, want)
	}
	if got.String() != "a" {
		t.Fatalf("String() = %q, want \"a\"", got.String())
	}
}

func TestTextManyRunes(t *testing.T) {
	got := Text("abc")
	if got.Code != tea.KeyExtended {
		t.Errorf("Code = %v, want KeyExtended", got.Code)
	}
	if got.Text != "abc" {
		t.Errorf("Text = %q, want \"abc\"", got.Text)
	}
}

func TestNoColor(t *testing.T) {
	in := "\x1b[1;38;2;255;0;0mhi\x1b[m \x1b[7mx\x1b[0m"
	out := NoColor(in)
	if s := ansi.Strip(out); s != "hi x" {
		t.Errorf("text = %q, want \"hi x\"", s)
	}
	if strings.Contains(out, "38;") || strings.Contains(out, "48;") {
		t.Errorf("colour left in %q", out)
	}
	if !strings.Contains(out, "\x1b[1m") {
		t.Errorf("bold lost in %q", out)
	}
	if !strings.Contains(out, "\x1b[7m") {
		t.Errorf("reverse video lost in %q", out)
	}
}
