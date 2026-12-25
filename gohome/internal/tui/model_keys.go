package tui

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"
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

	if m.mainSession().InFlight {
		m.cancelRunWith("Cancelled — press Ctrl+C again to quit")
		return m, nil
	}

	m.statusMsg = "Press Ctrl+C again to quit"
	return m, nil
}

func (m *Model) handleNormalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "esc" && m.fileSearchOpen() {
		m.fileSearching = false
		m.fileSearch.Hide()
		return m, nil
	}
	if key == "esc" && m.spinner.Active() && m.pullBackUnsent() {
		m.lastEsc = time.Time{}
		return m, nil
	}
	if key == "esc" && m.spinner.Active() {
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
	var texts []string
	status := unsentBackMsg
	if sv := m.sessions[m.focused]; sv != nil && sv.PendingSteer != "" {
		ch := m.steerCh
		if sv.Depth > 0 {
			ch = m.childSteerCh
		}
		if text := drainSteer(ch); text != "" {
			texts = append(texts, text)
			sv.PendingSteer = ""
		} else {
			status = unsentBackSteerTakenMsg
		}
	}
	texts = append(texts, m.pendingMessages...)
	if len(texts) == 0 {
		return false
	}
	m.pendingMessages = m.pendingMessages[:0]
	m.restoreToEditor(texts...)
	m.statusMsg = status
	return true
}

func (m *Model) removeLastQueued() {
	if len(m.pendingMessages) > 0 {
		m.pendingMessages = m.pendingMessages[:len(m.pendingMessages)-1]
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
	return tea.Batch(m.editor.HandleInput(msg), m.updateFileSearch())
}

func (m *Model) handleTimelineKey(msg tea.KeyPressMsg) bool {
	if !m.timelineHasKeys() {
		return false
	}
	sv, ok := m.sessions[m.focused]
	switch msg.String() {
	case "ctrl+y":
		if !ok || m.cursor < 0 || m.cursor >= len(sv.Timeline) {
			return false
		}
		if err := clipboard.WriteAll(timelineEntryText(sv.Timeline[m.cursor])); err != nil {
			m.statusMsg = fmt.Sprintf("Copy failed: %v", err)
		} else {
			m.statusMsg = "Copied to clipboard"
		}
		return true
	case "left":
		if !ok || sv.Depth == 0 {
			return false
		}
		m.focusParent()
		return true
	case "up":
		if !m.moveCursor(-1) && ok && m.cursor >= 0 && m.cursor < len(sv.Timeline) &&
			m.chat.entryLineCount(&sv.Timeline[m.cursor], m.winW) > m.chat.maxHeight {
			m.scrollBy(-1)
		}
		return true
	case "down":
		if !m.moveCursor(1) && ok && m.cursor >= 0 && m.cursor < len(sv.Timeline) &&
			m.chat.entryLineCount(&sv.Timeline[m.cursor], m.winW) > m.chat.maxHeight {
			m.scrollBy(1)
		}
		return true
	}
	return false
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

func (m *Model) updateFileSearch() tea.Cmd {
	if q, ok := m.extractAtQuery(); ok && q != m.fileSearch.query {
		m.fileSearching = true
		m.fileSearch.query = q
		m.fileSearch.selected = 0
		m.fileSearch.offset = 0
		return debounceFileSearch(q)
	} else if !ok && m.fileSearching {
		m.fileSearching = false
		m.fileSearch.Hide()
	}
	return nil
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
	m.editor.HandlePaste(msg.Content)
	return m.updateFileSearch()
}

func (m *Model) confirmFileSearch() bool {
	if !m.fileSearchOpen() {
		return false
	}
	path := m.fileSearch.SelectedPath()
	if path != "" {
		m.replaceAtQuery(path)
	}
	m.fileSearching = false
	m.fileSearch.Hide()
	return true
}

func (m *Model) extractAtQuery() (string, bool) {
	val := m.editor.Value()
	idx := strings.LastIndex(val, "@")
	if idx < 0 {
		return "", false
	}
	if idx > 0 {
		prev := val[idx-1]
		if prev != ' ' && prev != '\t' && prev != '\n' {
			return "", false
		}
	}
	query := val[idx+1:]
	if strings.ContainsAny(query, " \t\n") {
		return "", false
	}
	if query == "" {
		return "", false
	}
	return query, true
}

func (m *Model) replaceAtQuery(replacement string) {
	val := m.editor.Value()
	idx := strings.LastIndex(val, "@")
	if idx < 0 {
		return
	}
	newVal := val[:idx] + "@" + replacement + " "
	m.editor.SetValue(newVal)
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
		m.editor.SetValue(strings.ReplaceAll(msg.Content, "\r", ""))
	}
}
