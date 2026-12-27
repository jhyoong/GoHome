package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

const doublePressWindow = 500 * time.Millisecond

const steerPendingMsg = "Message pending: the model reads it after the current step"

const (
	unsentBackMsg           = "Unsent messages are back in the editor"
	unsentBackSteerTakenMsg = "Queued messages are back in the editor; the model already has the pending one"
)

func (m *Model) handleKeyMsg(msg tea.KeyPressMsg) tea.Cmd {
	m.layoutPrompt()
	if msg.String() == "ctrl+c" {
		return m.handleCtrlC()
	}
	if m.promptOpen() {
		if msg.String() == "ctrl+z" {
			m.guardPrompts()
			return nil
		}
		if m.promptsDeaf() {
			return m.showBriefHint(promptDeafMsg)
		}
		m.dropHint(hintBrief)
	} else {
		m.lastInputAt = m.now()
	}
	if m.activeApproval != nil {
		return m.handleApprovalKey(msg)
	}
	if m.activeQuestion != nil {
		return m.handleQuestionKey(msg)
	}
	if m.activeModal != nil {
		return m.activeModal.HandleInput(msg)
	}
	return m.handleNormalKey(msg)
}

func (m *Model) handleCtrlC() tea.Cmd {
	now := m.now()
	doubleTap := now.Sub(m.lastCtrlC) < doublePressWindow
	m.lastCtrlC = now

	if doubleTap {
		return tea.Quit
	}

	if m.parkedPromptOpen() {
		return m.parkAgain()
	}
	if m.activeApproval != nil {
		cmd := m.resolveApproval(guard.ApprovalDecision{Outcome: guard.Deny})
		m.statusMsg = "Approval dismissed"
		return cmd
	}
	if m.activeQuestion != nil {
		cmd := m.resolveQuestion(QuestionReply{Stop: true})
		m.statusMsg = "Question dismissed"
		return cmd
	}

	if m.runActive() {
		m.cancelRunWith("Cancelled. Press Ctrl+C twice quickly to quit")
		return nil
	}

	return m.showBriefHint("Press Ctrl+C again to quit")
}

func (m *Model) handleNormalKey(msg tea.KeyPressMsg) tea.Cmd {
	key := msg.String()
	if key == "esc" && m.fileSearchOpen() {
		m.fileSearch.Hide()
		return nil
	}
	if key == "esc" && m.runActive() && m.pullBackUnsent() {
		m.lastEsc = time.Time{}
		return nil
	}
	if key == "esc" && m.run == runRunning {
		now := m.now()
		if now.Sub(m.lastEsc) < doublePressWindow {
			m.lastEsc = time.Time{}
			m.cancelRun()
			return nil
		}
		m.lastEsc = now
		return m.showBriefHint("Press Esc again to cancel")
	}

	var cmd tea.Cmd
	switch key {
	case "ctrl+right", "ctrl+shift+right":
		m.focusStep(1)
	case "ctrl+left", "ctrl+shift+left":
		m.focusStep(-1)
	case "shift+tab":
		m.toggleAuto()
	case "ctrl+h":
		m.openHelpOverlay()
	case "ctrl+z":
		m.openBackgroundMenu()
	case "pgup":
		m.scrollPage(false)
	case "pgdown":
		m.scrollPage(true)
	case "ctrl+d":
		m.removeLastQueued()
	case "ctrl+y":
		cmd = m.copySelectedEntry()
	default:
		if m.editorHidden() {
			m.handleReadOnlyKey(msg)
		} else {
			cmd = m.handleEditorKey(msg)
		}
	}
	return cmd
}

func (m *Model) editorHidden() bool {
	return m.focusedSession().Completed
}

func (m *Model) timelineHasKeys() bool {
	return m.editorHidden() || strings.TrimSpace(m.editor.Value()) == ""
}

func (m *Model) fileSearchOpen() bool {
	return m.fileSearch.visible && !m.editorHidden()
}

func (m *Model) handleReadOnlyKey(msg tea.KeyPressMsg) {
	if msg.String() == "enter" {
		m.activateSelectedEntry()
		return
	}
	m.handleTimelineKey(msg)
}

func (m *Model) pullBackUnsent() bool {
	var steers []unsentMsg
	status := unsentBackMsg
	if sv := m.focusedSession(); sv.PendingSteer != "" {
		if steer, ok := m.takeBackSteer(sv, false); ok {
			steers = append(steers, steer)
		} else {
			status = unsentBackSteerTakenMsg
		}
	}
	if !m.returnUnsent(steers...) {
		return false
	}
	m.statusMsg = status
	return true
}

func (m *Model) removeLastQueued() {
	if n := len(m.pendingMessages) - 1; n >= 0 {
		m.pendingMessages = m.pendingMessages[:n]
		m.statusMsg = fmt.Sprintf("Removed last queued message (%d remaining)", n)
	}
}

func (m *Model) handleEditorKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "tab":
		if !m.completeSlash() {
			m.confirmFileSearch()
		}
		return nil
	case "enter", "alt+enter", "shift+enter":
		return m.handleEnter(msg)
	case "ctrl+v", "alt+v":
		return m.startClipboardPaste()
	case "ctrl+g":
		return m.openExternalEditor()
	case "ctrl+p":
		m.editor.HistoryPrev()
		return nil
	case "ctrl+n":
		m.editor.HistoryNext()
		return nil
	}
	if m.fileSearchOpen() {
		switch msg.String() {
		case "up":
			m.fileSearch.move(-1)
			return nil
		case "down":
			m.fileSearch.move(1)
			return nil
		}
	}
	if m.handleTimelineKey(msg) {
		return nil
	}
	m.editor.HandleInput(msg)
	return nil
}

func (m *Model) handleTimelineKey(msg tea.KeyPressMsg) bool {
	if !m.timelineHasKeys() {
		return false
	}
	switch msg.String() {
	case "left":
		if m.focused == m.mainID {
			return false
		}
		m.setFocus(m.mainID)
		return true
	case "up":
		if !m.moveCursor(-1) && m.selectedOverflows() {
			m.scrollBy(-1)
		}
		return true
	case "down":
		if !m.moveCursor(1) && m.selectedOverflows() {
			m.scrollBy(1)
		}
		return true
	}
	return false
}

func (m *Model) selectedEntry() *TimelineEntry {
	sv := m.focusedSession()
	if m.cursor < 0 || m.cursor >= len(sv.Timeline) {
		return nil
	}
	return &sv.Timeline[m.cursor]
}

func (m *Model) selectedOverflows() bool {
	e := m.selectedEntry()
	return e != nil && m.chat.entryLineCount(e, m.winW) > m.chat.maxHeight
}

func (m *Model) moveCursor(delta int) bool {
	sv := m.focusedSession()
	for i := m.cursor + delta; i >= 0 && i < len(sv.Timeline); i += delta {
		if m.chat.entryLineCount(&sv.Timeline[i], m.winW) == 0 {
			continue
		}
		m.cursor = i
		m.rebuildViewport()
		m.syncChatHeight()
		m.chat.EnsureCursorVisible(m.winW)
		if delta > 0 && m.noneDrawAfter(sv, i) {
			m.chat.ReEnableAutoScrollIfAtBottom(m.winW)
		}
		return true
	}
	return false
}

func (m *Model) noneDrawAfter(sv *SessionView, i int) bool {
	for j := i + 1; j < len(sv.Timeline); j++ {
		if m.chat.entryLineCount(&sv.Timeline[j], m.winW) > 0 {
			return false
		}
	}
	return true
}

func (m *Model) scrollPage(down bool) {
	amt := max(m.chat.maxHeight/2, 1)
	if !down {
		amt = -amt
	}
	m.scrollBy(amt)
}

func (m *Model) scrollBy(delta int) {
	m.chat.Scroll(delta, m.winW)
}

func (m *Model) updateFileSearch(before string) tea.Cmd {
	text := m.editor.Value()
	if text == before {
		return nil
	}
	q, ok := atQuery(text)
	recalled := m.editor.history.Browsing()
	if ok && !recalled && q == m.fileSearch.query {
		return nil
	}
	if old, _ := atQuery(before); ok && m.editor.typed && q != old {
		return m.fileSearch.open(q)
	}
	m.fileSearch.Hide()
	return nil
}

func (m *Model) handlePaste(msg tea.PasteMsg) tea.Cmd {
	m.layoutPrompt()
	if !m.promptOpen() {
		m.lastInputAt = m.now()
	} else if m.promptsDeaf() {
		return nil
	}
	if ap := m.activeApproval; ap != nil {
		if ap.low {
			return nil
		}
		return ap.edit(msg)
	}
	if m.activeQuestion != nil {
		return m.activeQuestion.handlePaste(msg)
	}
	if m.activeModal != nil {
		if p, ok := m.activeModal.(Paster); ok {
			p.HandlePaste(msg.Content)
		}
		return nil
	}
	if m.editorHidden() {
		return nil
	}
	if msg.Content == "" {
		return m.startClipboardPaste()
	}
	m.editor.InsertText(msg.Content)
	return nil
}

func (m *Model) confirmFileSearch() bool {
	if !m.fileSearchOpen() {
		return false
	}
	path := m.fileSearch.SelectedPath()
	if !pathContains(path, m.fileSearch.query) {
		return true
	}
	m.replaceAtQuery(path)
	m.fileSearch.Hide()
	return true
}

func atQuery(text string) (string, bool) {
	word := text[strings.LastIndexAny(text, " \t\n")+1:]
	if len(word) < 2 || word[0] != '@' {
		return "", false
	}
	return word[1:], true
}

func (m *Model) replaceAtQuery(replacement string) {
	text := m.editor.Value()
	q, ok := atQuery(text)
	if !ok || q != m.fileSearch.query {
		return
	}
	m.editor.SetValue(strings.TrimSuffix(text, q) + replacement + " ")
}

func (m *Model) openExternalEditor() tea.Cmd {
	content := m.editor.Value()

	tmpFile, err := os.CreateTemp("", "gohome-*.md")
	if err != nil {
		m.statusMsg = fmt.Sprintf("editor: %v", err)
		return nil
	}
	tmpPath := tmpFile.Name()

	if _, err := tmpFile.WriteString(content); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		m.statusMsg = fmt.Sprintf("editor: %v", err)
		return nil
	}
	_ = tmpFile.Close()

	return tea.ExecProcess(editorCmd(tmpPath), func(err error) tea.Msg {
		defer func() { _ = os.Remove(tmpPath) }()
		if err != nil {
			return ExternalEditorMsg{Err: err}
		}
		data, readErr := os.ReadFile(tmpPath)
		if readErr != nil {
			return ExternalEditorMsg{Err: readErr}
		}
		return ExternalEditorMsg{Content: string(data)}
	})
}

func (m *Model) handleExternalEditorResult(msg ExternalEditorMsg) {
	if msg.Err != nil {
		m.statusMsg = fmt.Sprintf("editor: %v", msg.Err)
	} else {
		m.editor.SetValue(msg.Content)
	}
}
