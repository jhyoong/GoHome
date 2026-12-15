package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

// fillBackground paints bg behind the whole line and pads it with spaces to
// width. The background is re-applied after every reset inside the line,
// so styled spans keep it. When bg emits no escape codes (a style with no
// background), the line is returned unchanged with no padding.
func fillBackground(line string, width int, bg lipgloss.Style) string {
	seq, _, _ := strings.Cut(bg.Render("x"), "x")
	if seq == "" {
		return line
	}
	pad := max(width-VisualWidth(line), 0)
	return seq + reapplyAfterReset(line, seq) + strings.Repeat(" ", pad) + ansiReset
}

// selectLines marks the lines all[from:to] of an entry as selected, in place:
// the first line's margin becomes the selection marker, and every line gets
// the selection band. User prompts keep their own band and only get the
// marker. A negative from means the entry's first line is cut off, so there
// is no marker. all must not be shared with the line cache.
func selectLines(kind string, all []string, from, to, width int) {
	to = min(to, len(all))
	marker := from >= 0
	from = max(from, 0)
	if from >= to {
		return
	}
	if marker {
		all[from] = tlTheme.SelectionMarker.Render(selMarker) + " " + strings.TrimPrefix(all[from], margin)
	}
	if kind == KindUser {
		return
	}
	for i := from; i < to; i++ {
		all[i] = fillBackground(all[i], width, tlTheme.SelectionBand)
	}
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
