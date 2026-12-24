package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
	"github.com/jhyoong/GoHome/gohome/internal/session"
)

// slashCommands is the static list of available slash commands.
var slashCommands = []string{
	"/auto", "/background", "/cancel", "/clear-queue", "/compact", "/config", "/help", "/model", "/mouse", "/new", "/quit", "/resume", "/skills", "/systemprompt", "/tokens", "/yolo",
}

// slashComplete returns the commands in slashCommands that have prefix as a
// prefix, then "/<name>" for each skill name that does, skipping names that
// are built-in commands.
func slashComplete(prefix string, skillNames []string) []string {
	var out []string
	for _, cmd := range slashCommands {
		if strings.HasPrefix(cmd, prefix) {
			out = append(out, cmd)
		}
	}
	for _, name := range skillNames {
		if cmd := "/" + name; strings.HasPrefix(cmd, prefix) && !IsBuiltinCommand(cmd) {
			out = append(out, cmd)
		}
	}
	return out
}

// IsBuiltinCommand reports whether word (with its leading "/") is a built-in
// slash command.
func IsBuiltinCommand(word string) bool {
	return slices.Contains(slashCommands, word)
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
	case "/background":
		m.openBackgroundMenu()
	case "/clear-queue":
		n := len(m.pendingMessages)
		m.pendingMessages = m.pendingMessages[:0]
		m.statusMsg = fmt.Sprintf("Cleared %d queued message(s)", n)
	case "/quit":
		return tea.Quit
	case "/auto":
		m.toggleAuto()
	case "/yolo":
		m.slashYolo()
	case "/help":
		m.openHelpOverlay()
		m.statusMsg = ""
	case "/skills":
		m.slashSkills()
	case "/systemprompt":
		m.slashSystemPrompt()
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
		m.slashNew()
	case "/resume":
		m.slashResume(fields[1:])
	case "/model":
		m.slashModel(fields[1:])
	case "/mouse":
		m.slashMouse()
	case "/config":
		m.slashConfig()
	}
	return nil
}

// slashYolo toggles yolo mode.
func (m *Model) slashYolo() { m.toggleMode("YOLO", m.yolo, m.SetYolo, m.slashCB.Yolo) }

// slashSkills opens the /skills overlay.
func (m *Model) slashSkills() {
	if m.slashCB.Skills == nil {
		m.statusMsg = "/skills: not configured"
		return
	}
	m.activeModal = NewTextOverlay(m.slashCB.Skills(), m.overlayHeight(), func() { m.activeModal = nil })
	m.statusMsg = ""
}

// slashSystemPrompt opens the system prompt overlay.
func (m *Model) slashSystemPrompt() {
	if m.slashCB.SystemPrompt == nil {
		m.statusMsg = "/systemprompt: not configured"
		return
	}
	m.activeModal = NewTextOverlay(m.slashCB.SystemPrompt(), m.overlayHeight(), func() { m.activeModal = nil })
	m.statusMsg = ""
}

// slashCompact starts a compaction of the main session.
func (m *Model) slashCompact() tea.Cmd {
	// Compaction rewrites the history, so it waits for an idle session.
	if m.runActive() {
		m.statusMsg = "/compact: wait for the run to finish, or /cancel it"
		return nil
	}
	if m.parkPending {
		m.statusMsg = parkNeedsModelMsg
		return nil
	}
	sv := m.getOrCreateSession(m.mainID, 0)
	sv.InFlight = true
	m.mainRuns++
	m.statusMsg = ""
	sv.activity.apply(agent.Event{Kind: agent.EventCompacting}, m.now())
	m.spinner.Start("Compacting...")
	return tea.Batch(m.spinnerTickCmd(), m.sendInputCmd(agent.UserInput{Compact: true}))
}

// slashNew starts a new session.
func (m *Model) slashNew() {
	// A swap during a run would move the run's output to the new view.
	if m.runActive() {
		m.statusMsg = "/new: cancel the run first"
		return
	}
	if m.slashCB.NewSession == nil {
		m.statusMsg = "/new: not configured"
		return
	}
	id, err := m.slashCB.NewSession()
	if err != nil {
		m.statusMsg = fmt.Sprintf("/new: %v", err)
		return
	}
	m.dropOtherSessions(id)
	m.statusMsg = "New session: " + id
}

// slashResume opens the session browser. args is what follows the command;
// the first word pre-fills the filter.
func (m *Model) slashResume(args []string) {
	if m.runActive() {
		m.statusMsg = "/resume: cancel the run first"
		return
	}
	if m.slashCB.ListSessions == nil {
		m.statusMsg = "/resume: not configured"
		return
	}
	listings, err := m.slashCB.ListSessions()
	if err != nil {
		m.statusMsg = fmt.Sprintf("/resume: %v", err)
		return
	}
	if len(listings) == 0 {
		m.statusMsg = "No sessions found"
		return
	}
	sb := NewSessionBrowser(listings)
	sb.SetOnSelect(func(l session.Listing) {
		m.activeModal = nil
		if m.slashCB.ResumeSession == nil {
			m.statusMsg = "/resume: not configured"
			return
		}
		loaded, children, err := m.slashCB.ResumeSession(l)
		if err != nil {
			m.statusMsg = fmt.Sprintf("/resume: %v", err)
			return
		}
		// Drop the old views first. ShowResumed then adds the loaded
		// children to the one kept view.
		m.dropOtherSessions(loaded.ID)
		// A parked run starts when the key that closed the browser is done.
		m.ShowResumed(loaded, children)
		m.statusMsg = "Resumed: " + loaded.ID
	})
	sb.SetOnCancel(func() {
		m.activeModal = nil
	})
	sb.SetOnDelete(func(l session.Listing) bool {
		if l.ID == m.mainID || l.ID == m.focused {
			m.statusMsg = "Cannot delete the active session: " + l.ID
			return false
		}
		err := session.Remove(l.Path)
		if errors.Is(err, session.ErrLocked) {
			// Kept short, so it fits one line with a full session ID.
			m.statusMsg = "Cannot delete " + l.ID + ": it is open in another gohome process"
			return false
		}
		if err != nil {
			m.statusMsg = fmt.Sprintf("Failed to delete session %s: %v", l.ID, err)
			return false
		}
		m.statusMsg = "Deleted session: " + l.ID
		return true
	})
	if len(args) >= 1 {
		sb.SetQuery(args[0])
	}
	m.activeModal = sb
}

// slashModel switches the model by name, or opens the model selector when
// args is empty.
func (m *Model) slashModel(args []string) {
	if len(args) >= 1 {
		m.setModel(args[0])
		return
	}
	if len(m.settings.ModelConfig) == 0 {
		m.statusMsg = fmt.Sprintf("Current model: %s", m.modelName)
		return
	}
	ms := NewModelSelector(m.settings.ModelConfig, m.settings.DefaultModel)
	ms.SetOnSelect(func(configName string) {
		m.activeModal = nil
		m.setModel(configName)
	})
	ms.SetOnCancel(func() {
		m.activeModal = nil
	})
	m.activeModal = ms
}

// setModel switches to the model config called name and reports the result
// in the status line.
func (m *Model) setModel(name string) {
	if m.slashCB.SetModel == nil {
		m.statusMsg = "/model: not configured"
		return
	}
	model, ctxWin, err := m.slashCB.SetModel(name)
	if err != nil {
		m.statusMsg = fmt.Sprintf("/model: %v", err)
		return
	}
	m.SetActiveModel(name, model, ctxWin)
	m.settings.DefaultModel = name
	m.statusMsg = "Model set to " + name
}

// slashMouse toggles mouse capture.
func (m *Model) slashMouse() {
	m.mouseEnabled = !m.mouseEnabled
	// View applies mouseEnabled to the terminal.
	if m.mouseEnabled {
		m.statusMsg = "Mouse tracking ON (wheel scrolls; " + lowerFirst(mouseHintText(m.termProgram, m.goos)) + ")"
		return
	}
	m.statusMsg = "Mouse tracking OFF (native text selection, no mouse scroll)"
}

// slashConfig opens the settings editor.
func (m *Model) slashConfig() {
	if m.slashCB.OpenConfig == nil {
		m.statusMsg = "/config: not configured"
		return
	}
	if err := m.openSettingsEditor(tabGlobal); err != nil {
		m.statusMsg = fmt.Sprintf("/config: %v", err)
		return
	}
	m.statusMsg = ""
}

// completeSlash fills the editor with the first matching slash command + space.
// Returns true if a completion was applied.
func (m *Model) completeSlash() bool {
	val := m.editor.Value()
	if !strings.HasPrefix(val, "/") {
		return false
	}
	matches := slashComplete(val, m.skillNames)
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
	matches := slashComplete(val, m.skillNames)
	if len(matches) == 0 {
		return ""
	}
	parts := slices.Clone(matches)
	parts[0] = slashHighlight.Render(matches[0])
	return strings.Join(parts, "  ")
}

// ShowResumed shows the resumed session sess with its subagent children. When
// it waits at a parked tool call, the Model carries on that run by itself, once:
// when the program starts, after the key that opened the session, or when the
// setup wizard has closed with a working model.
func (m *Model) ShowResumed(sess *session.Session, children []*session.Session) {
	m.LoadResumedSession(sess.ID, sess.History, children)
	m.SetSessionUsage(sess.ID, sess.LastUsage)
	m.parkPending = sess.Parked != nil
	m.parkedCallID = ""
	if call := sess.ParkedCall(children); call != nil {
		m.parkedCallID = call.ToolUseID
	}
}

// LoadResumedSession shows a resumed session in the focused view and adds a
// view for each of its subagent children, the same way live subagents
// appear. A child is linked to the subagent tool entry whose tool_use ID the
// child recorded (ParentToolUseIDs). Children with no matching entry, for
// example after compaction removed it, still get a view but stay unlinked.
// All children are marked completed, so they are read-only.
func (m *Model) LoadResumedSession(id string, history []common.Message, children []*session.Session) {
	m.loadSessionViews(id, history, children, false)
	m.focusLastEntry(id)
}

// loadSessionViews fills the views of session id and its children for
// LoadResumedSession and the viewer. live is for a session that another
// process still runs: a child that has not ended and whose call has no result
// is then running, not completed.
func (m *Model) loadSessionViews(id string, history []common.Message, children []*session.Session, live bool) {
	sv := m.getOrCreateSession(id, 0)
	sv.Timeline = historyToTimeline(history)
	if missing := session.MissingImages(history); len(missing) > 0 {
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind: KindNotice,
			Text: sanitizeText("Saved images missing from this session (sent as text): " + strings.Join(missing, ", ")),
		})
	}
	sv.viewSaved = false

	for _, child := range children {
		childSV := m.getOrCreateSession(child.ID, 1)
		// The first user message of the history is already the task.
		childSV.Timeline = append([]TimelineEntry{childNotice(child.ID)}, historyToTimeline(child.History)...)
		childSV.viewSaved = false
		childSV.Usage = child.LastUsage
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
		childSV.InFlight = live && child.EndReason == "" && last != nil && !last.hasResult
		childSV.Completed = !childSV.InFlight
		if last == nil || last.hasResult {
			closeOpenCalls(childSV.Timeline)
		}
		// The view ends with what the last linked call returned. A call
		// with no saved result (the run stopped first) adds nothing.
		if last != nil && last.ToolResult != "" {
			childSV.Timeline = append(childSV.Timeline, returnedEntry(last.ToolResult, last.Status == "error"))
		}
	}
}

// focusLastEntry makes session id the focused main session, on its last entry
// and following the bottom.
func (m *Model) focusLastEntry(id string) {
	m.focused = id
	m.mainID = id
	m.cursor = len(m.sessions[id].Timeline) - 1
	m.chat.ScrollToBottom()
	m.rebuildViewport()
}

// SetSessionUsage sets the context usage of session id, for a session loaded
// from a file. It does nothing if there is no such view.
func (m *Model) SetSessionUsage(id string, usage common.Usage) {
	if sv := m.sessions[id]; sv != nil {
		sv.Usage = usage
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
	m.contextNotice = ""
	m.parkPending = false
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
	return slices.Contains(slashCommands, fields[0])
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
func (m *Model) toggleAuto() { m.toggleMode("AUTO", m.auto, m.SetAuto, m.slashCB.Auto) }

// toggleMode flips a mode that is now on with set, shows "<label> mode ON"
// or "OFF", and passes the new state to notify, if set.
func (m *Model) toggleMode(label string, on bool, set, notify func(bool)) {
	on = !on
	set(on)
	m.statusMsg = label + " mode OFF"
	if on {
		m.statusMsg = label + " mode ON"
	}
	if notify != nil {
		notify(on)
	}
}
