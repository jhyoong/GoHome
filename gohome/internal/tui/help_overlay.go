package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

type HelpOverlay struct {
	text    string
	scroll  int
	maxH    int
	onClose func()
}

func NewHelpOverlay(maxH int, onClose func()) *HelpOverlay {
	return NewTextOverlay(strings.Join(helpLines, "\n"), maxH, onClose)
}

func NewTextOverlay(text string, maxH int, onClose func()) *HelpOverlay {
	text, _ = showControls(strings.ReplaceAll(text, "\r\n", "\n"))
	return &HelpOverlay{text: text, maxH: maxH, onClose: onClose}
}

func (o *HelpOverlay) SetMaxH(h int) { o.maxH = h }

func (o *HelpOverlay) Render(width int) []string {
	lines := strings.Split(o.text, "\n")
	if width > 0 {
		lines = wrapKeepIndent(o.text, width)
	}
	total := len(lines)

	viewH := max(o.maxH-1, 1)

	maxScroll := max(total-viewH, 0)
	o.scroll = min(o.scroll, maxScroll)

	end := min(o.scroll+viewH, total)
	visible := lines[o.scroll:end]

	var sb strings.Builder
	sb.WriteString(strings.Join(visible, "\n"))
	sb.WriteString("\n")

	if maxScroll == 0 || o.scroll >= maxScroll {
		sb.WriteString("Esc to close · --END--")
	} else {
		sb.WriteString("Esc to close · Press down for more")
	}

	return []string{sb.String()}
}

func (o *HelpOverlay) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		o.onClose()
	case "up", "left":
		if o.scroll > 0 {
			o.scroll--
		}
	case "down", "right":
		o.scroll++
	case "pgup":
		o.scroll = max(o.scroll-5, 0)
	case "pgdown":
		o.scroll += 5
	}
	return nil
}
