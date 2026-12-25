package tui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
)

type clipboardCopyMsg struct{ err error }

func (m *Model) copySelectedEntry() tea.Cmd {
	sv := m.sessions[m.focused]
	if m.copyBusy || !m.timelineHasKeys() || sv == nil || m.cursor < 0 || m.cursor >= len(sv.Timeline) {
		return nil
	}
	m.copyBusy = true
	write, text := m.copyText, timelineEntryText(sv.Timeline[m.cursor])
	return func() tea.Msg {
		done := make(chan error, 1)
		go func() { done <- write(text) }()
		select {
		case err := <-done:
			return clipboardCopyMsg{err}
		case <-time.After(clipboardTimeout):
			return clipboardCopyMsg{fmt.Errorf("no answer after %s", clipboardTimeout)}
		}
	}
}

func (m *Model) handleClipboardCopy(msg clipboardCopyMsg) {
	m.copyBusy = false
	if msg.err != nil {
		m.statusMsg = fmt.Sprintf("Copy failed: %v", msg.err)
		return
	}
	m.statusMsg = "Copied to clipboard"
}
