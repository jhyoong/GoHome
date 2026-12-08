// Package tuitest holds small helpers for TUI tests: key messages for typed
// text and a colour filter for rendered output.
package tuitest

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

// Text returns the key press for typed text s. For one rune, Code is that
// rune. For more than one, Code is tea.KeyExtended. Text is s in both cases.
func Text(s string) tea.KeyPressMsg {
	if r, n := utf8.DecodeRuneInString(s); n > 0 && n == len(s) {
		return tea.KeyPressMsg{Code: r, Text: s}
	}
	return tea.KeyPressMsg{Code: tea.KeyExtended, Text: s}
}

// NoColor removes the colours from s and keeps text attributes such as bold
// and reverse video. Golden files and text checks use it, because Lip Gloss
// v2 always renders full colour.
func NoColor(s string) string {
	var b strings.Builder
	w := colorprofile.Writer{Forward: &b, Profile: colorprofile.ASCII}
	_, _ = w.Write([]byte(s))
	return b.String()
}
