package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// fillBackground paints bg behind the whole line and pads it with spaces to
// width. The background is re-applied after every reset inside the line,
// so styled spans keep it. When bg emits no escape codes (for example under
// the ASCII color profile), the line is returned unchanged with no padding.
func fillBackground(line string, width int, bg lipgloss.Style) string {
	seq, _, _ := strings.Cut(bg.Render("x"), "x")
	if seq == "" {
		return line
	}
	pad := width - VisualWidth(StripAnsi(line))
	if pad < 0 {
		pad = 0
	}
	return seq + strings.ReplaceAll(line, ansiResetSeq, ansiResetSeq+seq) + strings.Repeat(" ", pad) + ansiResetSeq
}
