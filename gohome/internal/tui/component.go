package tui

import tea "charm.land/bubbletea/v2"

type Interactive interface {
	Render(width int) []string
	HandleInput(msg tea.KeyPressMsg) tea.Cmd
}

type Paster interface {
	HandlePaste(text string)
}
