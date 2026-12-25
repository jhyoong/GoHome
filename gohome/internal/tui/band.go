package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/tui/style"
)

func fillBackground(line string, width int, bg lipgloss.Style) string {
	seq, _, _ := strings.Cut(bg.Render("x"), "x")
	if seq == "" {
		return line
	}
	pad := max(width-VisualWidth(line), 0)
	return seq + reapplyAfterReset(line, seq) + strings.Repeat(" ", pad) + ansiReset
}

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

func selectRow(line string, width int) string {
	if rest, ok := strings.CutPrefix(line, selMarker); ok {
		line = tlTheme.SelectionMarker.Render(selMarker) + rest
	}
	return fillBackground(line, width, tlTheme.SelectionBand)
}

func (m *Model) SetTheme(cfg config.ThemeConfig) {
	var warns []string
	tlTheme, warns = style.DefaultTimeline().WithColors(cfg.Selection, cfg.InlineCodeHighlights)
	themeVersion++
	for _, w := range warns {
		m.AddTimelineEntry(m.focused, TimelineEntry{Kind: KindNotice, Text: w})
	}
}
