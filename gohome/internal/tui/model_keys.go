package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

const steerPendingMsg = "Message pending: the model reads it after the current step"

const (
	unsentBackMsg           = "Unsent messages are back in the editor"
	unsentBackSteerTakenMsg = "Queued messages are back in the editor; the model already has the pending one"
)

func (m *Model) handleKeyMsg(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m.handleCtrlC()
	}
	if m.promptOpen() {
		if msg.String() == "ctrl+z" {
			m.guardPrompts()
			return m, nil
		}
		if m.promptsDeaf() {
			m.statusMsg = promptDeafMsg
			return m, nil
		}
		if m.statusMsg == promptDeafMsg {
			m.statusMsg = ""
		}
	} else {
		m.lastInputAt = m.now()
	}
	if m.activeApproval != nil {
		return m, m.handleApprovalKey(msg)
	}
	if m.activeQuestion != nil {
		return m, m.handleQuestionKey(msg)
	}
	if m.activeModal != nil {
		cmd := m.activeModal.HandleInput(msg)
		return m, cmd
	}
	return m.handleNormalKey(msg)
}

func (m *Model) handleCtrlC() (tea.Model, tea.Cmd) {
	now := time.Now()
	doubleTap := now.Sub(m.lastCtrlC) < 500*time.Millisecond
	m.lastCtrlC = now

	if doubleTap {
		return m, tea.Quit
	}

	if m.parkedPromptOpen() {
		return m, m.parkAgain()
	}
	if m.activeApproval != nil {
		cmd := m.resolveApproval(guard.ApprovalDecision{Outcome: guard.Deny})
		m.statusMsg = "Approval dismissed"
		return m, cmd
	}
	if m.activeQuestion != nil {
		cmd := m.resolveQuestion(QuestionReply{Stop: true})
		m.statusMsg = "Question dismissed"
		return m, cmd
	}

	if m.runActive() {
		m.cancelRunWith("Cancelled. Press Ctrl+C twice quickly to quit")
		return m, nil
	}

	m.statusMsg = "Press Ctrl+C again to quit"
	return m, nil
}

func (m *Model) handleNormalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "esc" && m.fileSearchOpen() {
		m.closeFileSearch()
		return m, nil
	}
	if key == "esc" && m.runActive() && m.pullBackUnsent() {
		m.lastEsc = time.Time{}
		return m, nil
	}
	if key == "esc" && m.run == runRunning {
		now := time.Now()
		if now.Sub(m.lastEsc) < 500*time.Millisecond {
			m.lastEsc = time.Time{}
			m.cancelRun()
		} else {
			m.lastEsc = now
			m.statusMsg = "Press Esc again to cancel"
		}
		return m, nil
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
	return m, cmd
}

func (m *Model) editorHidden() bool {
	sv := m.sessions[m.focused]
	return sv != nil && sv.Completed
}

func (m *Model) timelineHasKeys() bool {
	return m.editorHidden() || strings.TrimSpace(m.editor.Value()) == ""
}

func (m *Model) fileSearchOpen() bool {
	return m.fileSearching && m.fileSearch.visible && !m.editorHidden()
}

func (m *Model) handleReadOnlyKey(msg tea.KeyPressMsg) {
	if msg.String() == "enter" {
		m.activateSelectedEntry()
		return
	}
	m.handleTimelineKey(msg)
}

func (m *Model) pullBackUnsent() bool {
	var steered []*SessionView
	status := unsentBackMsg
	if sv := m.sessions[m.focused]; sv != nil && sv.PendingSteer != "" {
		ch := m.steerCh
		if sv.Depth > 0 {
			ch = m.childSteerCh
		}
		if drainSteer(ch) != "" {
			steered = append(steered, sv)
		} else {
			status = unsentBackSteerTakenMsg
		}
	}
	if !m.returnUnsent(steered...) {
		return false
	}
	m.statusMsg = status
	return true
}

func (m *Model) removeLastQueued() {
	if len(m.pendingMessages) > 0 {
		m.cutQueue(len(m.pendingMessages) - 1)
		m.statusMsg = fmt.Sprintf("Removed last queued message (%d remaining)", len(m.pendingMessages))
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
			m.fileSearch.MoveUp()
			return nil
		case "down":
			m.fileSearch.MoveDown()
			return nil
		}
	}
	if m.handleTimelineKey(msg) {
		return nil
	}
	return m.editor.HandleInput(msg)
}

func (m *Model) handleTimelineKey(msg tea.KeyPressMsg) bool {
	if !m.timelineHasKeys() {
		return false
	}
	sv, ok := m.sessions[m.focused]
	switch msg.String() {
	case "left":
		if !ok || sv.Depth == 0 {
			return false
		}
		m.focusParent()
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
	sv := m.sessions[m.focused]
	if sv == nil || m.cursor < 0 || m.cursor >= len(sv.Timeline) {
		return nil
	}
	return &sv.Timeline[m.cursor]
}

func (m *Model) selectedOverflows() bool {
	e := m.selectedEntry()
	return e != nil && m.chat.entryLineCount(e, m.winW) > m.chat.maxHeight
}

func (m *Model) moveCursor(delta int) bool {
	sv, ok := m.sessions[m.focused]
	if !ok {
		return false
	}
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
	m.chat.DisableAutoScroll(m.winW)
	if delta < 0 {
		m.chat.ScrollUp(-delta)
		return
	}
	m.chat.ScrollDown(delta)
	m.chat.ReEnableAutoScrollIfAtBottom(m.winW)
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
		m.fileSearching = true
		m.fileSearch.query = q
		m.fileSearch.selected = 0
		m.fileSearch.offset = 0
		return debounceFileSearch(q)
	}
	m.closeFileSearch()
	return nil
}

func (m *Model) closeFileSearch() {
	m.stopSearch()
	m.fileSearching = false
	m.fileSearch.Hide()
}

func (m *Model) handlePaste(msg tea.PasteMsg) tea.Cmd {
	if !m.promptOpen() {
		m.lastInputAt = m.now()
	} else if m.promptsDeaf() {
		return nil
	}
	if ap := m.activeApproval; ap != nil {
		var cmd tea.Cmd
		switch {
		case ap.sudoStage:
			ap.sudoErr = ""
			ap.passwordInput, cmd = ap.passwordInput.Update(msg)
		case ap.steering:
			ap.steerInput, cmd = ap.steerInput.Update(msg)
		case ap.editing:
			ap.patternErr = ""
			ap.patternInput, cmd = ap.patternInput.Update(msg)
		}
		return cmd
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
	m.closeFileSearch()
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
