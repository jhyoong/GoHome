package tui

import tea "charm.land/bubbletea/v2"

// Component is the rendering contract for all TUI elements.
// Render returns terminal lines for the given available width.
// A component that has nothing to show returns an empty slice (zero height).
type Component interface {
	Render(width int) []string
}

// Interactive is a Component that can also receive keyboard input.
type Interactive interface {
	Component
	HandleInput(msg tea.KeyPressMsg) tea.Cmd
}

// Paster is a component that accepts pasted text.
type Paster interface {
	HandlePaste(text string)
}
