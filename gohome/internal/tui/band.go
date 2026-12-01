package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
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

// selectLines returns a copy of an entry's cached lines marked as selected:
// the first line's margin becomes the selection marker, and every line gets
// the selection band. User prompts keep their own band and only get the
// marker. The cached lines are not modified.
func selectLines(kind string, lines []string, width int) []string {
	out := make([]string, len(lines))
	copy(out, lines)
	out[0] = tlTheme.SelectionMarker.Render(selMarker) + " " + strings.TrimPrefix(out[0], margin)
	if kind == KindUser {
		return out
	}
	for i, l := range out {
		out[i] = fillBackground(l, width, tlTheme.SelectionBand)
	}
	return out
}

// selectRow styles a selected list row: the leading selection marker is
// colored and the row gets the selection band, padded to width.
func selectRow(line string, width int) string {
	if rest, ok := strings.CutPrefix(line, selMarker); ok {
		line = tlTheme.SelectionMarker.Render(selMarker) + rest
	}
	return fillBackground(line, width, tlTheme.SelectionBand)
}

// SetTheme applies the theme colours from settings. Invalid values keep
// the default and add a notice to the focused session's timeline. Call it
// once at startup, before the first render.
func (m *Model) SetTheme(cfg config.ThemeConfig) {
	var warns []string
	tlTheme, warns = style.DefaultTimeline().WithColors(cfg.Selection, cfg.InlineCodeHighlights)
	for _, w := range warns {
		m.AddTimelineEntry(m.focused, TimelineEntry{Kind: KindNotice, Text: w})
	}
}
