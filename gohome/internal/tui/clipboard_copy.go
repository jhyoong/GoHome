package tui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"
)

type clipboardCopyMsg struct{ err error }

func (m *Model) copySelectedEntry() tea.Cmd {
	entry := m.selectedEntry()
	if m.copyBusy || !m.timelineHasKeys() || entry == nil {
		return nil
	}
	m.copyBusy = true
	write, text := m.copyText, timelineEntryText(*entry)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), clipboardTimeout)
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- write(ctx, text) }()
		select {
		case err := <-done:
			if ctx.Err() == nil {
				return clipboardCopyMsg{err}
			}
		case <-ctx.Done():
		}
		return clipboardCopyMsg{fmt.Errorf("no answer after %s", clipboardTimeout)}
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
