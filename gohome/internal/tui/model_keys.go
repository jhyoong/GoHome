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

// steerPendingMsg is the status shown when a message typed during a run is
// accepted. The agent reads it only after the current tool call or reply
// ends; until then it shows as pending below the chat, not in the chat.
const steerPendingMsg = "Message pending: the model reads it after the current step"

// unsentBackMsg and unsentBackSteerTakenMsg are the statuses shown when Esc
// pulled unsent messages back (pullBackUnsent). The second one is for a
// pending message that the agent had already read.
const (
	unsentBackMsg           = "Unsent messages are back in the editor"
	unsentBackSteerTakenMsg = "Queued messages are back in the editor; the model already has the pending one"
)

// handleKeyMsg is the top-level key dispatch. It implements a priority cascade:
// Ctrl+C, approval or question, activeModal, then normal editing/navigation keys.
func (m *Model) handleKeyMsg(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m.handleCtrlC()
	}
	if m.promptOpen() {
		if msg.String() == "ctrl+z" {
			// The menu does not open over a prompt. The user may not have seen
			// the prompt yet, so the next key can be meant for the menu.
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

// handleCtrlC handles Ctrl+C presses: double-tap quits, single tap cancels
// active approval, question or in-flight turn, or records tap for future double-tap.
// At the prompt of a parked call, one tap parks it again and quits.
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

	// Cancel targets the main run, whichever view is focused.
	if m.mainSession().InFlight {
		m.cancelRunWith("Cancelled — press Ctrl+C again to quit")
		return m, nil
	}

	m.statusMsg = "Press Ctrl+C again to quit"
	return m, nil
}

// handleNormalKey handles key presses in normal (non-modal) editing mode.
// The Esc rules come first. Every other key goes to one function.
func (m *Model) handleNormalKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	// Esc closes the file popup before it can count towards cancelling a run.
	if key == "esc" && m.fileSearching && m.fileSearch.visible {
		m.fileSearching = false
		m.fileSearch.Hide()
		return m, nil
	}
	// Esc puts unsent messages back first. It does not count towards a cancel.
	if key == "esc" && m.spinner.Active() && m.pullBackUnsent() {
		m.lastEsc = time.Time{}
		return m, nil
	}
	if key == "esc" && m.spinner.Active() {
		// Cancelling needs two presses within 500ms to avoid accidents.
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
	// macOS keeps Ctrl+Left/Right for switching Spaces, so Ctrl+Shift+Left/Right
	// does the same.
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
	case "tab":
		if !m.completeSlash() {
			m.confirmFileSearch()
		}
	case "enter", "alt+enter", "shift+enter":
		cmd = m.handleEnter(msg)
	case "ctrl+d":
		m.removeLastQueued()
	case "ctrl+v", "alt+v":
		cmd = m.startClipboardPaste()
	case "ctrl+g":
		cmd = m.openExternalEditor()
	case "ctrl+p":
		m.editor.HistoryPrev()
	case "ctrl+n":
		m.editor.HistoryNext()
	default:
		cmd = m.handleEditorKey(msg)
	}
	return m, cmd
}

// pullBackUnsent puts the messages the model has not read back into the
// editor: the pending message of the focused view, then the queued ones. A
// pending message the agent already took stays, it shows in the chat soon. It
// reports whether anything was put back.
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

// removeLastQueued drops the newest queued message.
func (m *Model) removeLastQueued() {
	if len(m.pendingMessages) > 0 {
		m.pendingMessages = m.pendingMessages[:len(m.pendingMessages)-1]
		m.statusMsg = fmt.Sprintf("Removed last queued message (%d remaining)", len(m.pendingMessages))
	}
}

// handleEditorKey handles keys that no shortcut took: file search arrows,
// timeline keys while the editor is empty, and editor text input.
func (m *Model) handleEditorKey(msg tea.KeyPressMsg) tea.Cmd {
	if m.fileSearching && m.fileSearch.visible {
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

// handleTimelineKey handles Ctrl+Y (copy), Left (back to the parent view) and
// Up/Down (move the cursor) while the editor is empty. It returns true when
// it used the key.
func (m *Model) handleTimelineKey(msg tea.KeyPressMsg) bool {
	if strings.TrimSpace(m.editor.Value()) != "" {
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
		// The editor has nowhere to move on an empty line, so the key is free.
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

// moveCursor moves the cursor to the nearest entry in the direction of delta
// (-1 up, 1 down) that draws at least one line. It returns false and leaves
// the cursor in place when there is none.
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

// noneDrawAfter reports whether no entry after index i draws a line.
func (m *Model) noneDrawAfter(sv *SessionView, i int) bool {
	for j := i + 1; j < len(sv.Timeline); j++ {
		if m.chat.entryLineCount(&sv.Timeline[j], m.winW) > 0 {
			return false
		}
	}
	return true
}

// scrollPage scrolls the chat by half a page.
func (m *Model) scrollPage(down bool) {
	amt := max(m.chat.maxHeight/2, 1)
	if !down {
		amt = -amt
	}
	m.scrollBy(amt)
}

// scrollBy scrolls the chat by delta lines; a negative delta scrolls up.
// The chat stops following the bottom, and follows it again when a scroll
// down reaches it.
func (m *Model) scrollBy(delta int) {
	m.chat.DisableAutoScroll(m.winW)
	if delta < 0 {
		m.chat.ScrollUp(-delta)
		return
	}
	m.chat.ScrollDown(delta)
	m.chat.ReEnableAutoScrollIfAtBottom(m.winW)
}

// updateFileSearch checks the editor for an @-prefix file search query after
// the text changed. It starts a search when the query is new and closes the
// popup when there is no query.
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

// handlePaste routes pasted text. While an approval or question is open, it goes
// to the focused text field, or is dropped when no field is focused. An open
// modal gets it if it accepts pastes. Otherwise it goes to the editor.
func (m *Model) handlePaste(msg tea.PasteMsg) tea.Cmd {
	if !m.promptOpen() {
		m.lastInputAt = m.now()
	} else if m.promptsDeaf() {
		return nil
	}
	if ap := m.activeApproval; ap != nil {
		var cmd tea.Cmd
		// Same order as handleApprovalKey.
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
	if msg.Content == "" {
		return m.startClipboardPaste()
	}
	m.editor.HandlePaste(msg.Content)
	return m.updateFileSearch()
}

// confirmFileSearch applies the selected file search result to the editor
// and closes the popup. Returns true if a selection was made.
func (m *Model) confirmFileSearch() bool {
	if !m.fileSearching || !m.fileSearch.visible {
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

// extractAtQuery returns the word following the last '@' in the editor when that
// '@' is at the start of the input or preceded by whitespace. Returns ("", false)
// when the pattern is absent or the query contains whitespace.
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

// replaceAtQuery replaces the @<word> fragment in the editor with @replacement
// followed by a trailing space (to prevent re-triggering the search).
func (m *Model) replaceAtQuery(replacement string) {
	val := m.editor.Value()
	idx := strings.LastIndex(val, "@")
	if idx < 0 {
		return
	}
	newVal := val[:idx] + "@" + replacement + " "
	m.editor.SetValue(newVal)
}

// openExternalEditor writes the current editor content to a temp file, launches
// the user's preferred editor ($VISUAL / $EDITOR / vi), and returns a Cmd that
// sends an ExternalEditorMsg when the editor exits.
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

// handleExternalEditorResult processes the result of an external editor invocation.
func (m *Model) handleExternalEditorResult(msg ExternalEditorMsg) {
	if msg.Err != nil {
		m.statusMsg = fmt.Sprintf("editor: %v", msg.Err)
	} else {
		// Drop \r so CRLF files do not leave stray carriage returns.
		m.editor.SetValue(strings.ReplaceAll(msg.Content, "\r", ""))
	}
}
