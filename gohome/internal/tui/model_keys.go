package tui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/guard"
)

// steerPendingMsg is the status shown when a message typed during a run is
// accepted. The agent reads it only after the current tool call or reply
// ends; until then it shows as pending below the chat, not in the chat.
const steerPendingMsg = "Message pending: the model reads it after the current step"

// handleKeyMsg is the top-level key dispatch. It implements a priority cascade:
// Ctrl+C, approval mode, activeModal, then normal editing/navigation keys.
func (m *Model) handleKeyMsg(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyCtrlC {
		return m.handleCtrlC()
	}
	if m.activeApproval != nil {
		return m, m.handleApprovalKey(msg)
	}
	if m.activeModal != nil {
		cmd := m.activeModal.HandleInput(msg)
		return m, cmd
	}
	return m.handleNormalKey(msg)
}

// handleCtrlC handles Ctrl+C presses: double-tap quits, single tap cancels
// active approval or in-flight turn, or records tap for future double-tap.
func (m *Model) handleCtrlC() (tea.Model, tea.Cmd) {
	now := time.Now()
	doubleTap := now.Sub(m.lastCtrlC) < 500*time.Millisecond
	m.lastCtrlC = now

	if doubleTap {
		return m, tea.Quit
	}

	if m.activeApproval != nil {
		cmd := m.resolveApproval(guard.ApprovalDecision{Outcome: guard.Deny})
		m.statusMsg = "Approval dismissed"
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
// This covers session focus switching, page scrolling, tab completion,
// enter/submit, external editor, file search navigation, timeline cursor,
// clipboard copy, and editor text input with @-query file search.
func (m *Model) handleNormalKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Esc closes the file popup before it can count towards cancelling a run.
	if msg.Type == tea.KeyEsc && m.fileSearching && m.fileSearch.visible {
		m.fileSearching = false
		m.fileSearch.Hide()
		return m, nil
	}
	if msg.Type == tea.KeyEsc && m.spinner.Active() {
		// Cancelling needs two presses within 500ms to avoid accidents.
		now := time.Now()
		if now.Sub(m.lastEsc) < 500*time.Millisecond {
			m.lastEsc = time.Time{}
			m.spinner.HandleInput(msg)
		} else {
			m.lastEsc = now
			m.statusMsg = "Press Esc again to cancel"
		}
		return m, nil
	}

	var cmds []tea.Cmd

	switch msg.Type {
	// macOS keeps Ctrl+Left/Right for switching Spaces, so Ctrl+Shift+Left/Right
	// does the same.
	case tea.KeyCtrlRight, tea.KeyCtrlShiftRight:
		m.focusNext()
	case tea.KeyCtrlLeft, tea.KeyCtrlShiftLeft:
		m.focusPrev()
	case tea.KeyShiftTab:
		m.toggleAuto()
		return m, nil
	case tea.KeyCtrlH:
		helpH := m.winH - m.stripHeight() - statusHeight - 2
		if helpH < 1 {
			helpH = 1
		}
		m.activeModal = NewHelpOverlay(helpH, func() { m.activeModal = nil })
		return m, nil
	case tea.KeyPgUp:
		scrollAmt := m.chat.maxHeight / 2
		if scrollAmt < 1 {
			scrollAmt = 1
		}
		m.chat.DisableAutoScroll(m.winW)
		m.chat.ScrollUp(scrollAmt)
	case tea.KeyPgDown:
		scrollAmt := m.chat.maxHeight / 2
		if scrollAmt < 1 {
			scrollAmt = 1
		}
		m.chat.DisableAutoScroll(m.winW)
		m.chat.ScrollDown(scrollAmt)
		m.chat.ReEnableAutoScrollIfAtBottom(m.winW)
	case tea.KeyTab:
		if m.completeSlash() {
			return m, nil
		}
		if m.confirmFileSearch() {
			return m, nil
		}
	case tea.KeyEnter:
		if msg.Alt {
			m.editor.InsertNewline()
		} else {
			if m.confirmFileSearch() {
				return m, nil
			}
			text := strings.TrimSpace(m.editor.Value())
			if text == "" {
				sv, ok := m.sessions[m.focused]
				if ok && m.cursor >= 0 && m.cursor < len(sv.Timeline) {
					entry := &sv.Timeline[m.cursor]
					if entry.Kind == KindTool && entry.ToolName == "subagent" {
						// A subagent line opens its child's view.
						if _, ok := m.sessions[entry.ChildSessionID]; ok && entry.ChildSessionID != "" {
							m.setFocus(entry.ChildSessionID)
						} else if st, _ := m.subagentStateOf(m.focused, entry); st == stateWaiting {
							m.statusMsg = "This subagent has not started yet"
						} else {
							m.statusMsg = "This subagent did not start"
						}
					} else if entry.Kind == KindTool || entry.Kind == KindThinking {
						m.chat.DisableAutoScroll(m.winW)
						entry.Expanded = !entry.Expanded
						m.rebuildViewport()
					}
				}
			} else if isSlashCommand(text) {
				cmd := m.handleSlashCommand(text)
				m.editor.SetValue("")
				m.chat.ScrollToBottom()
				m.rebuildViewport()
				if cmd != nil {
					cmds = append(cmds, cmd)
				}
			} else {
				sv := m.getOrCreateSession(m.focused, 0)
				if sv.Completed {
					m.statusMsg = "Session complete"
					m.editor.SetValue("")
				} else if sv.Depth > 0 && sv.InFlight && m.childSteerCh != nil {
					// The view of the running subagent steers that subagent
					// (ADR-002). Only one steer waits at a time. It stays
					// pending until the agent reports it delivered.
					sent := false
					if sv.PendingSteer == "" {
						select {
						case m.childSteerCh <- text:
							sent = true
						default:
						}
					}
					if sent {
						sv.PendingSteer = text
						m.editor.SetValue("")
						m.statusMsg = steerPendingMsg
					} else {
						m.statusMsg = "A message is already waiting for the subagent"
					}
				} else if sv.Depth > 0 || sv.ID != m.mainID {
					// Finished subagent views and the main view of a replaced
					// session are read-only; keep the text so the user can
					// send it from the current main session.
					m.statusMsg = "switch to the main session to send"
				} else if sv.InFlight {
					sent := false
					if m.steerCh != nil && sv.PendingSteer == "" {
						select {
						case m.steerCh <- text:
							sent = true
						default:
						}
					}
					if sent {
						// Shown below the chat until the agent reads it, so
						// it does not split the reply that is streaming.
						sv.PendingSteer = text
						m.editor.SetValue("")
						m.statusMsg = steerPendingMsg
					} else if len(m.pendingMessages) >= 10 {
						m.statusMsg = "Message queue full (10)"
					} else {
						m.pendingMessages = append(m.pendingMessages, text)
						m.editor.SetValue("")
					}
				} else {
					sv.Timeline = append(sv.Timeline, TimelineEntry{
						Kind: KindUser,
						Text: text,
					})
					sv.InFlight = true
					m.mainRuns++
					m.editor.SetValue("")
					m.statusMsg = ""
					m.cursor = len(sv.Timeline) - 1
					m.chat.ScrollToBottom()
					m.rebuildViewport()
					sv.activity.apply(agent.Event{Kind: agent.EventSending}, m.now())
					m.spinner.Start("Sending...")
					m.spinner.SetOnCancel(m.cancelRun)
					cmds = append(cmds, m.spinnerTickCmd())
					cmds = append(cmds, m.sendInputCmd(text))
				}
			}
			// The editor is cleared only when the text was taken.
			if text != "" && m.editor.Value() == "" {
				m.editor.AddHistory(text)
			}
		}
		return m, tea.Batch(cmds...)
	case tea.KeyCtrlD:
		if len(m.pendingMessages) > 0 {
			m.pendingMessages = m.pendingMessages[:len(m.pendingMessages)-1]
			m.statusMsg = fmt.Sprintf("Removed last queued message (%d remaining)", len(m.pendingMessages))
		}
		return m, nil
	case tea.KeyCtrlG:
		return m, m.openExternalEditor()
	case tea.KeyCtrlP:
		m.editor.HistoryPrev()
		return m, nil
	case tea.KeyCtrlN:
		m.editor.HistoryNext()
		return m, nil
	default:
		// File search navigation intercepts arrow keys.
		if m.fileSearching && m.fileSearch.visible {
			if msg.Type == tea.KeyUp {
				m.fileSearch.MoveUp()
				return m, nil
			}
			if msg.Type == tea.KeyDown {
				m.fileSearch.MoveDown()
				return m, nil
			}
		}
		// Timeline cursor navigation when editor is empty.
		if strings.TrimSpace(m.editor.Value()) == "" {
			if msg.Type == tea.KeyCtrlY {
				sv, ok := m.sessions[m.focused]
				if ok && m.cursor >= 0 && m.cursor < len(sv.Timeline) {
					text := timelineEntryText(sv.Timeline[m.cursor])
					if err := clipboard.WriteAll(text); err != nil {
						m.statusMsg = fmt.Sprintf("Copy failed: %v", err)
					} else {
						m.statusMsg = "Copied to clipboard"
					}
					return m, nil
				}
			}
			// Left goes back to the parent from a child view. The editor
			// has nowhere to move on an empty line, so the key is free.
			if msg.Type == tea.KeyLeft {
				if sv, ok := m.sessions[m.focused]; ok && sv.Depth > 0 {
					m.focusParent()
					return m, nil
				}
			}
			if msg.Type == tea.KeyUp {
				if m.cursor > 0 {
					m.cursor--
					m.rebuildViewport()
					m.syncChatHeight()
					m.chat.EnsureCursorVisible(m.winW)
				} else if m.cursor == 0 {
					sv, ok := m.sessions[m.focused]
					if ok && len(sv.Timeline) > 0 && m.chat.entryLineCount(&sv.Timeline[0], m.winW) > m.chat.maxHeight {
						m.chat.ScrollUp(1)
					}
				}
				return m, nil
			}
			if msg.Type == tea.KeyDown {
				sv, ok := m.sessions[m.focused]
				if ok && m.cursor < len(sv.Timeline)-1 {
					m.cursor++
					m.rebuildViewport()
					m.syncChatHeight()
					m.chat.EnsureCursorVisible(m.winW)
					if m.cursor == len(sv.Timeline)-1 {
						m.chat.ReEnableAutoScrollIfAtBottom(m.winW)
					}
				} else if ok && m.cursor >= 0 && m.cursor < len(sv.Timeline) {
					if m.chat.entryLineCount(&sv.Timeline[m.cursor], m.winW) > m.chat.maxHeight {
						m.chat.DisableAutoScroll(m.winW)
						m.chat.ScrollDown(1)
						m.chat.ReEnableAutoScrollIfAtBottom(m.winW)
					}
				}
				return m, nil
			}
		}
		cmd := m.editor.HandleInput(msg)
		if cmd != nil {
			cmds = append(cmds, cmd)
		}
		// Check for @-prefix file search.
		if q, ok := m.extractAtQuery(); ok && q != m.fileSearch.query {
			m.fileSearching = true
			m.fileSearch.query = q
			m.fileSearch.selected = 0
			m.fileSearch.offset = 0
			cmds = append(cmds, debounceFileSearch(q))
		} else if !ok && m.fileSearching {
			m.fileSearching = false
			m.fileSearch.Hide()
		}
	}

	return m, tea.Batch(cmds...)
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
// sends an externalEditorMsg when the editor exits.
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

	editorCmd := os.Getenv("VISUAL")
	if editorCmd == "" {
		editorCmd = os.Getenv("EDITOR")
	}
	if editorCmd == "" {
		editorCmd = "vi"
	}

	c := exec.Command(editorCmd, tmpPath)
	return tea.ExecProcess(c, func(err error) tea.Msg {
		defer func() { _ = os.Remove(tmpPath) }()
		if err != nil {
			return externalEditorMsg{Err: err}
		}
		data, readErr := os.ReadFile(tmpPath)
		if readErr != nil {
			return externalEditorMsg{Err: readErr}
		}
		return externalEditorMsg{Content: string(data)}
	})
}
