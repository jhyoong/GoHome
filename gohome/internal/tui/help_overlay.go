package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// HelpOverlay is a standalone scrollable text panel implementing Interactive.
// It shows the help text, or any text given to NewTextOverlay.
type HelpOverlay struct {
	text    string
	scroll  int
	maxH    int
	onClose func()
}

// NewHelpOverlay creates a HelpOverlay with the given viewport height and close
// callback. The callback is invoked when the user presses Esc.
func NewHelpOverlay(maxH int, onClose func()) *HelpOverlay {
	return NewTextOverlay(strings.Join(helpLines, "\n"), maxH, onClose)
}

// NewTextOverlay creates a scrollable overlay that shows text, wrapped to the
// render width.
func NewTextOverlay(text string, maxH int, onClose func()) *HelpOverlay {
	return &HelpOverlay{text: text, maxH: maxH, onClose: onClose}
}

// SetMaxH updates the viewport height (called when the window resizes).
func (o *HelpOverlay) SetMaxH(h int) { o.maxH = h }

// Render returns the visible slice of the wrapped text plus a footer hint.
func (o *HelpOverlay) Render(width int) []string {
	lines := strings.Split(o.text, "\n")
	if width > 0 {
		lines = wrapKeepIndent(o.text, width)
	}
	total := len(lines)

	// Reserve one line for the footer.
	viewH := o.maxH - 1
	if viewH < 1 {
		viewH = 1
	}

	// Clamp scroll offset.
	maxScroll := total - viewH
	if maxScroll < 0 {
		maxScroll = 0
	}
	if o.scroll > maxScroll {
		o.scroll = maxScroll
	}

	end := o.scroll + viewH
	if end > total {
		end = total
	}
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

// HandleInput processes key events for scrolling and closing.
func (o *HelpOverlay) HandleInput(msg tea.KeyMsg) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		o.onClose()
	case tea.KeyUp, tea.KeyLeft:
		if o.scroll > 0 {
			o.scroll--
		}
	case tea.KeyDown, tea.KeyRight:
		o.scroll++
	case tea.KeyPgUp:
		o.scroll -= 5
		if o.scroll < 0 {
			o.scroll = 0
		}
	case tea.KeyPgDown:
		o.scroll += 5
	}
	return nil
}
