package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var pendingStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Italic(true)

type PendingMessagesComponent struct {
	messages *[]string
}

func NewPendingMessages(messages *[]string) *PendingMessagesComponent {
	return &PendingMessagesComponent{messages: messages}
}

// Render shows the pending steer (sent to the agent, not read yet) and the
// queue (sent as a new prompt when the run ends). Both are left out of the
// chat until the model actually gets them.
func (p *PendingMessagesComponent) Render(width int, steer string) []string {
	var lines []string
	if steer != "" {
		lines = append(lines, pendingStyle.Render("Pending:"))
		lines = append(lines, pendingStyle.Render(pendingLine("  ", steer, width)))
	}
	if p.messages == nil || len(*p.messages) == 0 {
		return lines
	}
	lines = append(lines, pendingStyle.Render("Queued:"))
	for i, msg := range *p.messages {
		lines = append(lines, pendingStyle.Render(pendingLine(fmt.Sprintf("  [%d] ", i+1), msg, width)))
	}
	return lines
}

// pendingLine is prefix plus msg cut to fit width on one line.
func pendingLine(prefix, msg string, width int) string {
	maxW := width - VisualWidth(prefix)
	if maxW < 10 {
		maxW = 10
	}
	// One line per message: a multi-line message is joined with spaces.
	text := strings.ReplaceAll(sanitizeText(msg), "\n", " ")
	if VisualWidth(text) > maxW {
		text = TruncateText(text, maxW-3) + "..."
	}
	return prefix + text
}
