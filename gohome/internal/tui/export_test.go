package tui

import (
	"context"
	"time"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	clip "github.com/jhyoong/GoHome/gohome/internal/clipboard"
)

// Accessors and setters for tests in package tui_test.

// SetClipboardReader sets the function that reads the clipboard.
func (m *Model) SetClipboardReader(r func(context.Context) (clip.Content, error)) {
	m.readClipboard = r
}

// SetNowForTest sets the clock used for subagent times.
func (m *Model) SetNowForTest(now func() time.Time) { m.now = now }

// Focused returns the ID of the focused session.
func (m *Model) Focused() string { return m.focused }

// Sessions returns the session views.
func (m *Model) Sessions() map[string]*SessionView { return m.sessions }

// MouseEnabled reports whether mouse tracking is enabled.
func (m *Model) MouseEnabled() bool { return m.mouseEnabled }

// Yolo reports whether YOLO mode is on.
func (m *Model) Yolo() bool { return m.yolo }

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

// ShowHelp reports whether the help overlay is open.
func (m *Model) ShowHelp() bool {
	_, ok := m.activeModal.(*HelpOverlay)
	return ok
}

// OpenHelpOverlay opens the help overlay without going through key input.
func (m *Model) OpenHelpOverlay() { m.openHelpOverlay() }

// InputCh returns the channel that delivers submitted text to
// AwaitUserInput.
func (f *Frontend) InputCh() chan agent.UserInput { return f.input }

// EditorValue returns the text in the editor.
func (m *Model) EditorValue() string { return m.editor.Value() }

// Cursor returns the timeline cursor.
func (m *Model) Cursor() int { return m.cursor }

// SetCursor sets the timeline cursor.
func (m *Model) SetCursor(i int) { m.cursor = i }
