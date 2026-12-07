package tui

import (
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// slashCommands is the static list of available slash commands.
var slashCommands = []string{
	"/auto", "/cancel", "/clear-queue", "/compact", "/config", "/help", "/model", "/mouse", "/new", "/quit", "/resume", "/systemprompt", "/tokens", "/yolo",
}

// slashComplete returns all commands in slashCommands that have prefix as a prefix.
func slashComplete(prefix string) []string {
	var out []string
	for _, cmd := range slashCommands {
		if strings.HasPrefix(cmd, prefix) {
			out = append(out, cmd)
		}
	}
	return out
}

// handleSlashCommand parses and executes a slash command string. The caller
// checks it with isSlashCommand first, so the switch has a case for every
// command in slashCommands. It returns a tea.Cmd when an action requires one
// (e.g. tea.Quit), or nil.
func (m *Model) handleSlashCommand(raw string) tea.Cmd {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return nil
	}
	cmd := fields[0]
	switch cmd {
	case "/clear-queue":
		n := len(m.pendingMessages)
		m.pendingMessages = m.pendingMessages[:0]
		m.statusMsg = fmt.Sprintf("Cleared %d queued message(s)", n)
	case "/quit":
		return tea.Quit
	case "/auto":
		m.toggleAuto()
	case "/yolo":
		return m.slashYolo()
	case "/help":
		m.openHelpOverlay()
		m.statusMsg = ""
	case "/systemprompt":
		return m.slashSystemPrompt()
	case "/tokens":
		sv := m.sessions[m.focused]
		if sv != nil {
			m.activeModal = NewTokensOverlay(sv, m.modelName, m.contextWindow, func() { m.activeModal = nil })
			m.statusMsg = ""
		}
	case "/compact":
		return m.slashCompact()
	case "/cancel":
		if !m.runActive() {
			m.statusMsg = "Nothing to cancel"
			break
		}
		m.cancelRun()
	case "/new":
		return m.slashNew()
	case "/resume":
		return m.slashResume(fields[1:])
	case "/model":
		return m.slashModel(fields[1:])
	case "/mouse":
		return m.slashMouse()
	case "/config":
		return m.slashConfig(fields[1:])
	}
	return nil
}

// slashYolo toggles yolo mode.
func (m *Model) slashYolo() tea.Cmd {
	m.SetYolo(!m.yolo)
	if m.yolo {
		m.statusMsg = "YOLO mode ON"
	} else {
		m.statusMsg = "YOLO mode OFF"
	}
	if m.onYoloChange != nil {
		m.onYoloChange(m.yolo)
	}
	return nil
}

// slashSystemPrompt opens the system prompt overlay.
func (m *Model) slashSystemPrompt() tea.Cmd {
	if m.slashCB.SystemPrompt == nil {
		m.statusMsg = "/systemprompt: not configured"
		return nil
	}
	m.activeModal = NewTextOverlay(m.slashCB.SystemPrompt(), m.overlayHeight(), func() { m.activeModal = nil })
	m.statusMsg = ""
	return nil
}

// slashCompact starts a compaction of the main session.
func (m *Model) slashCompact() tea.Cmd {
	// Compaction rewrites the history, so it waits for an idle session.
	if m.runActive() {
		m.statusMsg = "/compact: wait for the run to finish, or /cancel it"
		return nil
	}
	sv := m.getOrCreateSession(m.mainID, 0)
	sv.InFlight = true
	m.mainRuns++
	m.statusMsg = ""
	sv.activity.apply(agent.Event{Kind: agent.EventCompacting}, m.now())
	m.spinner.Start("Compacting...")
	m.spinner.SetOnCancel(m.cancelRun)
	return tea.Batch(m.spinnerTickCmd(), m.sendInputCmd(agent.CompactRequest))
}

// slashNew starts a new session.
func (m *Model) slashNew() tea.Cmd {
	// A swap during a run would move the run's output to the new view.
	if m.runActive() {
		m.statusMsg = "/new: cancel the run first"
		return nil
	}
	if m.slashCB.NewSession == nil {
		m.statusMsg = "/new: not configured"
		return nil
	}
	id, err := m.slashCB.NewSession()
	if err != nil {
		m.statusMsg = fmt.Sprintf("/new: %v", err)
		return nil
	}
	m.dropOtherSessions(id)
	m.statusMsg = "New session: " + id
	return nil
}

// slashResume opens the session browser. args is what follows the command;
// the first word pre-fills the filter.
func (m *Model) slashResume(args []string) tea.Cmd {
	if m.runActive() {
		m.statusMsg = "/resume: cancel the run first"
		return nil
	}
	if m.slashCB.ListSessions == nil {
		m.statusMsg = "/resume: not configured"
		return nil
	}
	listings, err := m.slashCB.ListSessions()
	if err != nil {
		m.statusMsg = fmt.Sprintf("/resume: %v", err)
		return nil
	}
	if len(listings) == 0 {
		m.statusMsg = "No sessions found"
		return nil
	}
	sb := NewSessionBrowser(listings)
	sb.SetOnSelect(func(id string) {
		m.activeModal = nil
		var (
			loaded   *session.Session
			children []*session.Session
		)
		if m.slashCB.ResumeSession != nil {
			var err error
			loaded, children, err = m.slashCB.ResumeSession(id)
			if err != nil {
				m.statusMsg = fmt.Sprintf("/resume: %v", err)
				return
			}
		}
		var history []common.Message
		if loaded != nil {
			if loaded.ID != "" {
				id = loaded.ID
			}
			history = loaded.History
		}
		// Drop the old views first. LoadResumedSession then adds the
		// loaded children to the one kept view.
		m.dropOtherSessions(id)
		m.LoadResumedSession(id, history, children)
		if loaded != nil {
			m.SetSessionUsage(id, loaded.LastUsage, loaded.TotalTokens)
		}
		m.statusMsg = "Resumed: " + id
	})
	sb.SetOnCancel(func() {
		m.activeModal = nil
	})
	sb.SetOnDelete(func(l session.Listing) bool {
		if l.ID == m.mainID || l.ID == m.focused {
			m.statusMsg = "Cannot delete the active session: " + l.ID
			return false
		}
		if err := os.Remove(l.Path); err != nil {
			m.statusMsg = fmt.Sprintf("Failed to delete session %s: %v", l.ID, err)
			return false
		}
		m.statusMsg = "Deleted session: " + l.ID
		return true
	})
	if len(args) >= 1 {
		sb.SetFilter(args[0])
	}
	m.activeModal = sb
	return nil
}

// slashModel switches the model by name, or opens the model selector when
// args is empty.
func (m *Model) slashModel(args []string) tea.Cmd {
	if len(args) >= 1 {
		name := args[0]
		if m.slashCB.SetModel == nil {
			m.statusMsg = "/model: not configured"
			return nil
		}
		model, ctxWin, err := m.slashCB.SetModel(name)
		if err != nil {
			m.statusMsg = fmt.Sprintf("/model: %v", err)
			return nil
		}
		m.modelName = model
		m.configName = name
		if ctxWin > 0 {
			m.contextWindow = ctxWin
		}
		m.settings.DefaultModel = name
		m.statusMsg = "Model set to " + name
		return nil
	}
	if len(m.settings.ModelConfig) == 0 {
		m.statusMsg = fmt.Sprintf("Current model: %s", m.modelName)
		return nil
	}
	ms := NewModelSelector(m.settings.ModelConfig, m.settings.DefaultModel)
	ms.SetOnSelect(func(configName, _ string) {
		m.activeModal = nil
		if m.slashCB.SetModel == nil {
			m.statusMsg = "/model: not configured"
			return
		}
		model, ctxWin, err := m.slashCB.SetModel(configName)
		if err != nil {
			m.statusMsg = fmt.Sprintf("/model: %v", err)
			return
		}
		m.modelName = model
		m.configName = configName
		if ctxWin > 0 {
			m.contextWindow = ctxWin
		}
		m.settings.DefaultModel = configName
		m.statusMsg = "Model set to " + configName
	})
	ms.SetOnCancel(func() {
		m.activeModal = nil
	})
	m.activeModal = ms
	return nil
}

// slashMouse toggles mouse capture.
func (m *Model) slashMouse() tea.Cmd {
	m.mouseEnabled = !m.mouseEnabled
	// View applies mouseEnabled to the terminal.
	if m.mouseEnabled {
		m.statusMsg = "Mouse tracking ON (wheel scrolls; " + lowerFirst(mouseHintText(m.termProgram, m.goos)) + ")"
		return nil
	}
	m.statusMsg = "Mouse tracking OFF (native text selection, no mouse scroll)"
	return nil
}

// slashConfig opens the settings overlay.
func (m *Model) slashConfig(args []string) tea.Cmd {
	if m.slashCB.OpenConfig == nil {
		m.statusMsg = "/config: not configured"
		return nil
	}
	ann, err := m.slashCB.OpenConfig()
	if err != nil {
		m.statusMsg = fmt.Sprintf("/config: %v", err)
		return nil
	}
	m.openConfigOverlayWith(ann)
	m.statusMsg = ""
	return nil
}

// completeSlash fills the editor with the first matching slash command + space.
// Returns true if a completion was applied.
func (m *Model) completeSlash() bool {
	val := m.editor.Value()
	if !strings.HasPrefix(val, "/") {
		return false
	}
	matches := slashComplete(val)
	if len(matches) == 0 {
		return false
	}
	m.editor.SetValue(matches[0] + " ")
	return true
}

var slashHighlight = lipgloss.NewStyle().Bold(true)

// slashPalette renders the autocomplete list when input starts with '/'.
// Returns "" when not applicable.
func (m *Model) slashPalette() string {
	val := m.editor.Value()
	if !strings.HasPrefix(val, "/") {
		return ""
	}
	matches := slashComplete(val)
	if len(matches) == 0 {
		return ""
	}
	parts := make([]string, len(matches))
	parts[0] = slashHighlight.Render(matches[0])
	for i := 1; i < len(matches); i++ {
		parts[i] = matches[i]
	}
	return strings.Join(parts, "  ")
}

// LoadResumedSession shows a resumed session in the focused view and adds a
// view for each of its subagent children, the same way live subagents
// appear. A child is linked to the subagent tool entry whose tool_use ID the
// child recorded (ParentToolUseIDs). Children with no matching entry, for
// example after compaction removed it, still get a view but stay unlinked.
// All children are marked completed, so they are read-only.
func (m *Model) LoadResumedSession(id string, history []common.Message, children []*session.Session) {
	sv := m.getOrCreateSession(id, 0)
	sv.Timeline = historyToTimeline(history)
	sv.viewSaved = false

	for _, child := range children {
		childSV := m.getOrCreateSession(child.ID, 1)
		// The first user message of the history is already the task.
		childSV.Timeline = append([]TimelineEntry{childNotice(child.ID)}, historyToTimeline(child.History)...)
		childSV.viewSaved = false
		childSV.InFlight = false
		childSV.Completed = true
		childSV.Usage = child.LastUsage
		childSV.TotalTokens = child.TotalTokens
		childSV.EndReason = child.EndReason
		childSV.StartedAt = child.StartedAt
		// Elapsed spans the first start to the last end. The end time is
		// saved in whole seconds, so keep it from falling before the start.
		childSV.EndedAt = child.EndedAt
		if !child.EndedAt.IsZero() && child.EndedAt.Before(child.StartedAt) {
			childSV.EndedAt = child.StartedAt
		}

		// The first ID is the original call, the rest are resumes.
		var last *TimelineEntry
		for _, toolUseID := range child.ParentToolUseIDs {
			if toolUseID == "" {
				continue
			}
			for i := range sv.Timeline {
				e := &sv.Timeline[i]
				if e.Kind == KindTool && e.ToolName == "subagent" && e.ChildSessionID == "" && e.ToolUseID == toolUseID {
					e.ChildSessionID = child.ID
					m.childToParent[child.ID] = id
					if last == nil {
						childSV.Task = subagentCallTask(e)
					}
					last = e
					break
				}
			}
		}
		// The view ends with what the last linked call returned. A call
		// with no saved result (the run stopped first) adds nothing.
		if last != nil && last.ToolResult != "" {
			childSV.Timeline = append(childSV.Timeline, returnedEntry(last.ToolResult, last.Status == "error"))
		}
	}

	m.focused = id
	m.mainID = id
	m.cursor = len(sv.Timeline) - 1
	m.chat.ScrollToBottom()
	m.rebuildViewport()
}

// SetSessionUsage sets the context usage and token total of session id, for
// a session loaded from a file. It does nothing if there is no such view.
func (m *Model) SetSessionUsage(id string, usage common.Usage, total int) {
	if sv := m.sessions[id]; sv != nil {
		sv.Usage = usage
		sv.TotalTokens = total
	}
}

// dropOtherSessions removes every session view except keep, which becomes the
// focused main session. It creates the view for keep if there is none. The
// kept view starts on its last entry, following the bottom. Used by /new and
// /resume so views of earlier sessions do not pile up.
func (m *Model) dropOtherSessions(keep string) {
	sv := m.getOrCreateSession(keep, 0)
	sv.Depth = 0
	sv.viewSaved = false
	m.sessions = map[string]*SessionView{keep: sv}
	m.order = []string{keep}
	m.childToParent = map[string]string{}
	m.focused = keep
	m.mainID = keep
	m.cursor = len(sv.Timeline) - 1
	m.rebuildViewport()
	m.chat.SetScrollState(chatScroll{Auto: true})
}

// isSlashCommand reports whether text starts with a known slash command.
// Anything else, such as a pasted path, is sent as a normal message.
func isSlashCommand(text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	for _, cmd := range slashCommands {
		if fields[0] == cmd {
			return true
		}
	}
	return false
}

// lowerFirst lowercases the first letter of s.
func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// toggleAuto flips AUTO mode for /auto and Shift+Tab, shows the new state and
// tells the guard.
func (m *Model) toggleAuto() {
	m.SetAuto(!m.auto)
	if m.auto {
		m.statusMsg = "AUTO mode ON"
	} else {
		m.statusMsg = "AUTO mode OFF"
	}
	if m.onAutoChange != nil {
		m.onAutoChange(m.auto)
	}
}
