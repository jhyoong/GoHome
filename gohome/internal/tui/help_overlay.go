package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type HelpOverlay struct {
	text    string
	scroll  int
	maxH    int
	onClose func()
}

func NewHelpOverlay(onClose func()) *HelpOverlay {
	return NewTextOverlay(strings.Join(helpLines, "\n"), onClose)
}

func NewTextOverlay(text string, onClose func()) *HelpOverlay {
	text, _ = showControls(strings.ReplaceAll(text, "\r\n", "\n"))
	return &HelpOverlay{text: text, onClose: onClose}
}

func (o *HelpOverlay) SetMaxH(h int) { o.maxH = h }

func (o *HelpOverlay) Render(width int) []string {
	lines := strings.Split(o.text, "\n")
	if width > 0 {
		lines = wrapKeepIndent(o.text, width)
	}
	viewH := max(o.maxH-1, 1)
	last := max(len(lines)-viewH, 0)
	o.scroll = min(o.scroll, last)
	hint := "Esc to close · Press down for more"
	if o.scroll == last {
		hint = "Esc to close · --END--"
	}
	return append(slices.Clone(lines[o.scroll:min(o.scroll+viewH, len(lines))]), hint)
}

func (o *HelpOverlay) HandleInput(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		o.onClose()
	case "up", "left":
		o.scroll = max(o.scroll-1, 0)
	case "down", "right":
		o.scroll++
	case "pgup":
		o.scroll = max(o.scroll-5, 0)
	case "pgdown":
		o.scroll += 5
	}
	return nil
}
