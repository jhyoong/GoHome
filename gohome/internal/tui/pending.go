package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

var pendingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Italic(true)

func renderPending(width int, steer string, queued []string) []string {
	var lines []string
	if steer != "" {
		lines = append(lines, pendingStyle.Render("Pending:"))
		lines = append(lines, pendingStyle.Render(pendingLine("  ", steer, width)))
	}
	if len(queued) == 0 {
		return lines
	}
	lines = append(lines, pendingStyle.Render("Queued:"))
	for i, msg := range queued {
		lines = append(lines, pendingStyle.Render(pendingLine(fmt.Sprintf("  [%d] ", i+1), msg, width)))
	}
	return lines
}

func pendingLine(prefix, msg string, width int) string {
	maxW := width - VisualWidth(prefix)
	if maxW < 10 {
		maxW = 10
	}
	text := strings.ReplaceAll(sanitizeText(msg), "\n", " ")
	if VisualWidth(text) > maxW {
		text = TruncateText(text, maxW-3) + "..."
	}
	return prefix + text
}
