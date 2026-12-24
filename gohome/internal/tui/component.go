package tui

import tea "charm.land/bubbletea/v2"

type Component interface {
	Render(width int) []string
}

type Interactive interface {
	Component
	HandleInput(msg tea.KeyPressMsg) tea.Cmd
}

type Paster interface {
	HandlePaste(text string)
}
