package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// handleEnter handles Enter and the newline keys. Alt+Enter and Shift+Enter
// add a line. Plain Enter confirms a file search result, acts on the selected
// entry when the editor is empty, runs a slash command, or sends the text.
func (m *Model) handleEnter(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "alt+enter", "shift+enter":
		m.editor.InsertText("\n")
		return nil
	}
	if m.confirmFileSearch() {
		return nil
	}
	text := strings.TrimSpace(m.editor.Value())
	var cmd tea.Cmd
	switch {
	case text == "":
		m.activateSelectedEntry()
		return nil
	case isSlashCommand(text):
		cmd = m.runSlashFromEditor(text)
	default:
		cmd = m.submitText(text)
	}
	// The editor is cleared only when the text was taken.
	if m.editor.Value() == "" {
		m.editor.AddHistory(text)
	}
	return cmd
}

// activateSelectedEntry acts on the entry under the cursor: a subagent line
// opens its view, and a tool or thinking entry expands or collapses.
func (m *Model) activateSelectedEntry() {
	sv, ok := m.sessions[m.focused]
	if !ok || m.cursor < 0 || m.cursor >= len(sv.Timeline) {
		return
	}
	entry := &sv.Timeline[m.cursor]
	switch {
	case entry.Kind == KindTool && entry.ToolName == "subagent":
		if _, ok := m.sessions[entry.ChildSessionID]; ok && entry.ChildSessionID != "" {
			m.setFocus(entry.ChildSessionID)
		} else if st, _ := m.subagentStateOf(m.focused, entry); st == stateWaiting {
			m.statusMsg = "This subagent has not started yet"
		} else {
			m.statusMsg = "This subagent did not start"
		}
	case entry.Kind == KindTool || entry.Kind == KindThinking:
		m.chat.DisableAutoScroll(m.winW)
		entry.Expanded = !entry.Expanded
		m.rebuildViewport()
	}
}

// runSlashFromEditor runs a slash command typed in the editor.
func (m *Model) runSlashFromEditor(text string) tea.Cmd {
	// Cleared first: /cancel puts unsent messages into the editor.
	m.editor.SetValue("")
	cmd := m.handleSlashCommand(text)
	m.chat.ScrollToBottom()
	m.rebuildViewport()
	return cmd
}

// submitText sends text typed in the focused view. A completed session takes
// nothing. A running subagent view steers that subagent. Finished subagent
// views and replaced sessions are read-only. A busy main run steers or queues
// the text, and an idle one starts a new run. A parked call that could not be
// taken up yet comes first.
func (m *Model) submitText(text string) tea.Cmd {
	sv := m.getOrCreateSession(m.focused, 0)
	switch {
	case sv.Completed:
		m.statusMsg = "Session complete"
		m.editor.SetValue("")
	case sv.Depth > 0 && sv.InFlight && m.childSteerCh != nil:
		m.steerChild(sv, text)
	case sv.Depth > 0 || sv.ID != m.mainID:
		// Keep the text so the user can send it from the current main session.
		m.statusMsg = "switch to the main session to send"
	case m.parkPending:
		m.statusMsg = parkNeedsModelMsg
	case sv.InFlight:
		m.steerOrQueue(sv, text)
	default:
		return m.startRun(sv, text)
	}
	return nil
}

// steerChild sends text to the running subagent (ADR-002). Only one steer
// waits at a time. It stays pending until the agent reports it delivered.
func (m *Model) steerChild(sv *SessionView, text string) {
	if !m.trySteer(sv, m.childSteerCh, text) {
		m.statusMsg = "A message is already waiting for the subagent"
	}
}

// steerOrQueue sends text to the running main agent. When a steer is already
// waiting it queues the text instead, up to 10 messages.
func (m *Model) steerOrQueue(sv *SessionView, text string) {
	if m.trySteer(sv, m.steerCh, text) {
		return
	}
	if len(m.pendingMessages) >= 10 {
		m.statusMsg = "Message queue full (10)"
		return
	}
	m.pendingMessages = append(m.pendingMessages, text)
	m.editor.SetValue("")
}

// trySteer sends text on the steer channel ch when no steer of sv is waiting
// and ch has room. The text then shows as pending below the chat until the
// agent reads it, so it does not split the reply that is streaming. It
// reports whether the text was sent. A nil ch takes nothing.
func (m *Model) trySteer(sv *SessionView, ch chan string, text string) bool {
	if sv.PendingSteer != "" {
		return false
	}
	select {
	case ch <- text:
		sv.PendingSteer = text
		m.editor.SetValue("")
		m.statusMsg = steerPendingMsg
		return true
	default:
		return false
	}
}

// startRun adds text to the timeline and starts a new main run.
func (m *Model) startRun(sv *SessionView, text string) tea.Cmd {
	sv.Timeline = append(sv.Timeline, TimelineEntry{Kind: KindUser, Text: text})
	sv.InFlight = true
	m.mainRuns++
	m.editor.SetValue("")
	m.statusMsg = ""
	m.cursor = len(sv.Timeline) - 1
	m.chat.ScrollToBottom()
	m.rebuildViewport()
	sv.activity.apply(agent.Event{Kind: agent.EventSending}, m.now())
	m.spinner.Start("Sending...")
	return tea.Batch(m.spinnerTickCmd(), m.sendInputCmd(agent.UserInput{Text: text}))
}
