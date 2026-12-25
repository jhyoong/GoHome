package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

func (m *Model) handleEnter(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "alt+enter", "shift+enter":
		m.editor.InsertText("\n")
		return nil
	}
	if m.confirmFileSearch() {
		return nil
	}
	text := trimBlankLines(m.editor.Value())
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
	if m.editor.Value() == "" {
		m.editor.AddHistory(text)
	}
	return cmd
}

func trimBlankLines(s string) string {
	s = strings.TrimRightFunc(s, unicode.IsSpace)
	indent := len(s) - len(strings.TrimLeftFunc(s, unicode.IsSpace))
	return s[strings.LastIndex(s[:indent], "\n")+1:]
}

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

func (m *Model) runSlashFromEditor(text string) tea.Cmd {
	m.editor.SetValue("")
	cmd := m.handleSlashCommand(text)
	m.chat.ScrollToBottom()
	m.rebuildViewport()
	return cmd
}

func (m *Model) submitText(text string) tea.Cmd {
	sv := m.getOrCreateSession(m.focused, 0)
	switch {
	case sv.Depth > 0 && sv.ChildRunning && m.childSteerCh != nil:
		m.steerChild(sv, text)
	case sv.Depth > 0 || sv.ID != m.mainID:
		m.statusMsg = "switch to the main session to send"
	case m.parkPending:
		m.statusMsg = parkNeedsModelMsg
	case m.runActive():
		m.steerOrQueue(sv, text)
	default:
		return m.sendPrompt(sv, text)
	}
	return nil
}

func (m *Model) steerChild(sv *SessionView, text string) {
	if !m.trySteer(sv, m.childSteerCh, text) {
		m.statusMsg = "A message is already waiting for the subagent"
	}
}

func (m *Model) steerOrQueue(sv *SessionView, text string) {
	if m.run == runRunning && m.trySteer(sv, m.steerCh, text) {
		return
	}
	if len(m.pendingMessages) >= 10 {
		m.statusMsg = "Message queue full (10)"
		return
	}
	m.pendingMessages = append(m.pendingMessages, text)
	m.editor.SetValue("")
	if m.run == runStopping {
		m.statusMsg = "Message queued: " + stillStoppingMsg
	}
}

func (m *Model) trySteer(sv *SessionView, ch chan string, text string) bool {
	if sv.PendingSteer != "" {
		return false
	}
	select {
	case ch <- text:
		sv.PendingSteer = text
		sv.queuedBefore = len(m.pendingMessages)
		m.steerCount++
		sv.steerSeq = m.steerCount
		m.editor.SetValue("")
		m.statusMsg = steerPendingMsg
		return true
	default:
		return false
	}
}

func (m *Model) sendPrompt(sv *SessionView, text string) tea.Cmd {
	sv.Timeline = append(sv.Timeline, TimelineEntry{Kind: KindUser, Text: text})
	m.editor.SetValue("")
	m.statusMsg = ""
	m.cursor = len(sv.Timeline) - 1
	m.chat.ScrollToBottom()
	m.rebuildViewport()
	sv.activity.apply(agent.Event{Kind: agent.EventSending}, m.now())
	return m.startRun(agent.UserInput{Text: text})
}
