package tui

import "time"

// Accessors and setters for tests in package tui_test.

// SetNowForTest sets the clock used for subagent times.
func (m *Model) SetNowForTest(now func() time.Time) { m.now = now }

// Focused returns the ID of the focused session.
func (m *Model) Focused() string { return m.focused }

// Sessions returns the session views.
func (m *Model) Sessions() map[string]*SessionView { return m.sessions }

// Chat returns the chat component.
func (m *Model) Chat() *ChatComponent { return m.chat }

// MouseEnabled reports whether mouse tracking is enabled.
func (m *Model) MouseEnabled() bool { return m.mouseEnabled }

// Yolo reports whether YOLO mode is on.
func (m *Model) Yolo() bool { return m.yolo }

// Auto reports whether AUTO mode is on.
func (m *Model) Auto() bool { return m.auto }

// StatusMsg returns the transient status message.
func (m *Model) StatusMsg() string { return m.statusMsg }

// OpenTokensOverlay opens the /tokens overlay without going through the
// editor.
func (m *Model) OpenTokensOverlay() {
	sv := m.sessions[m.focused]
	if sv == nil {
		return
	}
	m.activeModal = NewTokensOverlay(sv, m.modelName, m.contextWindow, func() { m.activeModal = nil })
}

// SetPendingMessages sets the pending message queue.
func (m *Model) SetPendingMessages(msgs []string) { m.pendingMessages = msgs }

// GetPendingMessages returns the pending message queue.
func (m *Model) GetPendingMessages() []string { return m.pendingMessages }

// ShowHelp reports whether the help overlay is open.
func (m *Model) ShowHelp() bool {
	_, ok := m.activeModal.(*HelpOverlay)
	return ok
}

// OpenHelpOverlay opens the help overlay without going through key input.
func (m *Model) OpenHelpOverlay() { m.openHelpOverlay() }

// InputCh returns the channel that delivers submitted text to
// AwaitUserInput.
func (f *Frontend) InputCh() chan string { return f.input }

// ScrollTop returns the scroll offset (the top visible line).
func (c *ChatComponent) ScrollTop() int { return c.scrollTop }

// EditorValue returns the text in the editor.
func (m *Model) EditorValue() string { return m.editor.Value() }

// Cursor returns the timeline cursor.
func (m *Model) Cursor() int { return m.cursor }

// SetCursor sets the timeline cursor.
func (m *Model) SetCursor(i int) { m.cursor = i }
