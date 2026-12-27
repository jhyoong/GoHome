package tui

import (
	"encoding/json"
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

var slashCommands = []string{
	"/auto", "/background", "/cancel", "/clear-queue", "/compact", "/config", "/help", "/model", "/mouse", "/new", "/quit", "/resume", "/skills", "/systemprompt", "/tokens", "/yolo",
}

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

func IsBuiltinCommand(word string) bool {
	return slices.Contains(slashCommands, word)
}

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
		m.pendingMessages = nil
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

func (m *Model) slashYolo() { m.toggleMode("YOLO", m.yolo, m.SetYolo, m.slashCB.Yolo) }

func (m *Model) slashSkills() {
	if m.slashCB.Skills == nil {
		m.statusMsg = "/skills: not configured"
		return
	}
	m.activeModal = NewTextOverlay(m.slashCB.Skills(), m.overlayHeight(), func() { m.activeModal = nil })
	m.statusMsg = ""
}

func (m *Model) slashSystemPrompt() {
	if m.slashCB.SystemPrompt == nil {
		m.statusMsg = "/systemprompt: not configured"
		return
	}
	m.activeModal = NewTextOverlay(m.slashCB.SystemPrompt(), m.overlayHeight(), func() { m.activeModal = nil })
	m.statusMsg = ""
}

func (m *Model) slashCompact() tea.Cmd {
	if m.refusedByRun("/compact", "wait for the run to finish, or /cancel it") {
		return nil
	}
	if m.parkPending {
		m.statusMsg = parkNeedsModelMsg
		return nil
	}
	m.statusMsg = ""
	m.mainSession().activity.apply(agent.Event{Kind: agent.EventCompacting}, m.now())
	return m.startRun(agent.UserInput{Compact: true})
}

func (m *Model) slashNew() {
	if m.refusedByRun("/new", "cancel the run first") {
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

func (m *Model) slashResume(args []string) {
	if m.refusedByRun("/resume", "cancel the run first") {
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
		m.dropOtherSessions(loaded.ID)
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

func (m *Model) slashModel(args []string) {
	if len(args) >= 1 {
		m.setModel(args[0])
		return
	}
	if len(m.settings.ModelConfig) == 0 {
		m.statusMsg = fmt.Sprintf("Current model: %s", m.modelName)
		return
	}
	ms := NewModelSelector(m.settings.ModelConfig, m.configName)
	ms.SetOnSelect(func(configName string) {
		m.activeModal = nil
		m.setModel(configName)
	})
	ms.SetOnCancel(func() {
		m.activeModal = nil
	})
	m.activeModal = ms
}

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
	m.statusMsg = "Model set to " + name
}

func (m *Model) slashMouse() {
	m.mouseEnabled = !m.mouseEnabled
	if m.mouseEnabled {
		m.statusMsg = "Mouse tracking ON (wheel scrolls; " + lowerFirst(mouseHintText(m.termProgram, m.goos)) + ")"
		return
	}
	m.statusMsg = "Mouse tracking OFF (native text selection, no mouse scroll)"
}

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

func (m *Model) ShowResumed(sess *session.Session, children []*session.Session) {
	m.LoadResumedSession(sess.ID, sess.History, children)
	m.SetSessionUsage(sess.ID, sess.LastUsage)
	m.parkPending = sess.Parked != nil
	m.parkedCallID = ""
	if call := sess.ParkedCall(children); call != nil {
		m.parkedCallID = call.ToolUseID
	}
}

func (m *Model) LoadResumedSession(id string, history []common.Message, children []*session.Session) {
	m.loadSessionViews(id, history, children, false)
	m.focusLastEntry(id)
}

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

	linkSavedCalls(sv.Timeline, children)
	for _, child := range children {
		childSV := m.getOrCreateSession(child.ID, 1)
		childSV.Timeline = append([]TimelineEntry{childNotice(child.ID)}, historyToTimeline(child.History)...)
		childSV.viewSaved = false
		childSV.Usage = child.LastUsage
		childSV.EndReason = child.EndReason
		childSV.StartedAt = child.StartedAt
		childSV.EndedAt = child.EndedAt
		if !child.EndedAt.IsZero() && child.EndedAt.Before(child.StartedAt) {
			childSV.EndedAt = child.StartedAt
		}

		var last *TimelineEntry
		for i := range sv.Timeline {
			e := &sv.Timeline[i]
			if !isSubagentCall(e) || e.ChildSessionID != child.ID {
				continue
			}
			if last == nil {
				m.childToParent[child.ID] = id
				childSV.Task = subagentCallTask(e)
			}
			last = e
		}
		childSV.ChildRunning = live && child.EndReason == "" && last != nil && !last.hasResult
		childSV.Completed = !childSV.ChildRunning
		if last == nil || last.hasResult {
			closeOpenCalls(childSV.Timeline)
		}
		if last != nil && last.ToolResult != "" {
			childSV.Timeline = append(childSV.Timeline, returnedEntry(last.ToolResult, last.Status == "error"))
		}
	}
}

func linkSavedCalls(entries []TimelineEntry, children []*session.Session) {
	unlinked := make([][]string, len(children))
	for c, child := range children {
		unlinked[c] = child.ParentToolUseIDs
	}
	take := func(e *TimelineEntry) (childID string) {
		var in struct {
			ResumeID string `json:"resume_id"`
		}
		_ = json.Unmarshal([]byte(e.Text), &in)
		for c, child := range slices.Backward(children) {
			ids := unlinked[c]
			at := len(ids) - 1
			for at >= 0 && ids[at] != e.ToolUseID {
				at--
			}
			started := at == 0 && in.ResumeID == ""
			resumed := at >= 0 && in.ResumeID == child.ID
			if started || resumed {
				unlinked[c] = ids[:at]
				return child.ID
			}
		}
		return ""
	}
	// Old calls may be compacted away.
	for i := len(entries) - 1; i >= 0; i-- {
		if e := &entries[i]; isSubagentCall(e) && e.ToolUseID != "" && e.Skip == "" {
			e.ChildSessionID = take(e)
		}
	}
}

func (m *Model) focusLastEntry(id string) {
	m.focused = id
	m.mainID = id
	m.cursor = len(m.sessions[id].Timeline) - 1
	m.chat.ScrollToBottom()
	m.rebuildViewport()
}

func (m *Model) SetSessionUsage(id string, usage common.Usage) {
	if sv := m.sessions[id]; sv != nil {
		sv.Usage = usage
	}
}

func (m *Model) dropOtherSessions(keep string) {
	sv := m.getOrCreateSession(keep, 0)
	sv.Depth = 0
	sv.viewSaved = false
	m.sessions = map[string]*SessionView{keep: sv}
	m.order = []string{keep}
	m.childToParent = map[string]string{}
	m.focused = keep
	m.mainID = keep
	m.parkPending = false
	m.cursor = len(sv.Timeline) - 1
	m.rebuildViewport()
	m.chat.SetScrollState(chatScroll{Auto: true})
}

func isSlashCommand(text string) bool {
	fields := strings.Fields(text)
	return len(fields) > 0 && IsBuiltinCommand(fields[0])
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func (m *Model) toggleAuto() { m.toggleMode("AUTO", m.auto, m.SetAuto, m.slashCB.Auto) }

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
