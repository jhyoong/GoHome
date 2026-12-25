// Package tuitest holds TUI test helpers.
package tuitest

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
)

func Text(s string) tea.KeyPressMsg {
	if r, n := utf8.DecodeRuneInString(s); n > 0 && n == len(s) {
		return tea.KeyPressMsg{Code: r, Text: s}
	}
	return tea.KeyPressMsg{Code: tea.KeyExtended, Text: s}
}

func NoColor(s string) string {
	var b strings.Builder
	w := colorprofile.Writer{Forward: &b, Profile: colorprofile.ASCII}
	_, _ = w.Write([]byte(s))
	return b.String()
}
