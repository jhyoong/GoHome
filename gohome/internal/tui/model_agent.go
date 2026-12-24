package tui

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
	"github.com/jhyoong/GoHome/gohome/internal/config"
	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

func (m *Model) handleAgentEvent(msg AgentEventMsg) tea.Cmd {
	ev := msg.Ev
	sv := m.getOrCreateSession(msg.SessionID, 1)
	var dequeuedCmd tea.Cmd

	switch ev.Kind {
	case agent.EventThinkingDelta:
		m.appendDelta(sv, KindThinking, ev.ThinkingDelta)

	case agent.EventTokenDelta:
		m.appendDelta(sv, KindAssistant, ev.TextDelta)

	case agent.EventToolCallDone:
		m.onToolCallDone(sv, ev)

	case agent.EventToolResult:
		m.onToolResult(sv, ev)

	case agent.EventToolDenied:
		text := "Tool call denied. Waiting for your input."
		if sv.Depth > 0 {
			text = "Tool call denied. The subagent stopped; the main session continues."
		}
		sv.Timeline = append(sv.Timeline, TimelineEntry{Kind: KindNotice, Text: text})
		sv.InFlight = sv.Depth == 0 && m.mainRuns > 0

	case agent.EventUsageUpdated:
		if ev.Usage != nil {
			sv.Usage = *ev.Usage
			m.checkContextWarnings(sv)
		}

	case agent.EventCompacted:
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind: KindNotice,
			Text: fmt.Sprintf("Context compacted: %s -> %s tokens", formatTokens(ev.CompactBefore), formatTokens(ev.CompactAfter)),
		})
		if used := sv.Usage.Total(); used > 0 {
			sv.Usage = common.Usage{InputTokens: max(used-ev.CompactBefore+ev.CompactAfter, ev.CompactAfter)}
		}
		sv.warned80 = false
		sv.warned95 = false
		if sv.Depth == 0 {
			m.contextNotice = ""
		}

	case agent.EventSteerDelivered:
		sv.PendingSteer = ""
		if m.statusMsg == steerPendingMsg {
			m.statusMsg = ""
		}
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind:   KindUser,
			Text:   ev.SteerText,
			Images: imageLabels(ev.Images),
		})
		if msg.SessionID == m.focused {
			m.cursor = len(sv.Timeline) - 1
		}

	case agent.EventUserImages:
		for i := len(sv.Timeline) - 1; i >= 0; i-- {
			if sv.Timeline[i].Kind == KindUser {
				sv.Timeline[i].Images = imageLabels(ev.Images)
				sv.Timeline[i].cachedLines = nil
				break
			}
		}

	case agent.EventRewound:
		m.onRewound(sv, ev)

	case agent.EventNotice:
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind: KindNotice,
			Text: sanitizeText(ev.Notice),
		})

	case agent.EventTurnDone:
		m.onTurnDone(sv, ev)

	case agent.EventRunDone:
		dequeuedCmd = m.onRunDone(sv, msg.SessionID)

	case agent.EventSessionStarted:
		m.onSessionStarted(ev)

	case agent.EventSessionEnded:
		m.onSessionEnded(sv, ev)

	case agent.EventSessionSwapped:
		m.mainID = ev.SessionID
		m.getOrCreateSession(ev.SessionID, 0).Depth = 0
		m.setFocus(ev.SessionID)
		m.statusMsg = "Switched to session: " + ev.SessionID

	case agent.EventError:
		m.onError(sv, ev)
	}

	return m.afterAgentEvent(msg, sv, dequeuedCmd)
}

func (m *Model) appendDelta(sv *SessionView, kind string, text string) {
	sv.InFlight = true
	n := len(sv.Timeline)
	if n > 0 && sv.Timeline[n-1].Kind == kind {
		appendStreamText(&sv.Timeline[n-1], text)
		return
	}
	entry := TimelineEntry{Kind: kind, Expanded: kind == KindThinking}
	appendStreamText(&entry, text)
	sv.Timeline = append(sv.Timeline, entry)
}

func (m *Model) onToolCallDone(sv *SessionView, ev agent.Event) {
	toolName := sanitizeText(ev.ToolName)
	inputText := sanitizeText(ev.InputJSON)
	entry := TimelineEntry{
		Kind:      KindTool,
		ToolName:  toolName,
		ToolUseID: ev.ToolCallID,
		Text:      inputText,
		Status:    "pending",
	}
	if toolName == "edit" {
		entry.DiffPreview = buildDiffPreview(ev.InputJSON)
	}
	sv.Timeline = append(sv.Timeline, entry)
}

func (m *Model) onToolResult(sv *SessionView, ev agent.Event) {
	content := ""
	isErr := false
	toolUseID := ""
	if ev.Result != nil {
		content = capToolOutput(sanitizeText(ev.Result.Content))
		isErr = ev.Result.IsError
		toolUseID = ev.Result.ToolUseID
	}
	e := pendingToolEntry(sv.Timeline, toolUseID)
	if e == nil {
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind:       KindTool,
			ToolResult: content,
			hasResult:  true,
			Status:     toolStatus(isErr),
		})
		return
	}
	e.ToolResult = content
	e.hasResult = true
	e.Status = toolStatus(isErr)
	if ev.Result != nil {
		e.Duration = ev.Result.Duration
	}
	childID, toolName := e.ChildSessionID, e.ToolName
	if childSV, ok := m.sessions[childID]; ok && childID != "" {
		childSV.Completed = true
		childSV.Timeline = append(childSV.Timeline, returnedEntry(content, isErr))
		if childID == m.focused {
			m.rebuildViewport()
		}
	}
	if toolName == "shell" && m.sudoPasswordCache != "" && sudoRejected(content) {
		m.sudoPasswordCache = ""
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind: KindNotice,
			Text: "Cached sudo password was rejected and cleared",
		})
	}
}

func pendingToolEntry(entries []TimelineEntry, id string) *TimelineEntry {
	for i := len(entries) - 1; i >= 0; i-- {
		e := &entries[i]
		if e.Kind != KindTool || e.hasResult {
			continue
		}
		if id != "" && e.ToolUseID != "" && e.ToolUseID != id {
			continue
		}
		return e
	}
	return nil
}

func toolStatus(isErr bool) string {
	if isErr {
		return "error"
	}
	return "success"
}

func (m *Model) onTurnDone(sv *SessionView, ev agent.Event) {
	if ev.TurnStats != nil && ev.TurnStats.Elapsed > 0 {
		tps := float64(ev.TurnStats.OutputTokens) / ev.TurnStats.Elapsed.Seconds()
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind:      KindStats,
			TurnStats: &TurnStatsData{TurnStats: *ev.TurnStats, TPS: tps},
		})
	}
}

func (m *Model) onRunDone(sv *SessionView, sessionID string) tea.Cmd {
	sv.InFlight = false
	if sv.Depth != 0 {
		return nil
	}
	if m.mainRuns > 0 {
		m.mainRuns--
	}
	m.dismissAllPrompts()
	m.guardNextPrompt = false
	sv.InFlight = m.mainRuns > 0
	if m.mainRuns == 0 {
		m.takePendingSteer(sv, m.steerCh)
	}
	if m.mainRuns != 0 || len(m.pendingMessages) == 0 {
		return nil
	}
	combined := m.joinQueued()
	m.pendingMessages = m.pendingMessages[:0]
	sv.Timeline = append(sv.Timeline, TimelineEntry{
		Kind: KindUser,
		Text: combined,
	})
	sv.InFlight = true
	m.mainRuns++
	if sessionID == m.focused {
		m.cursor = len(sv.Timeline) - 1
	}
	sv.activity.apply(agent.Event{Kind: agent.EventSending}, m.now())
	return m.sendInputCmd(agent.UserInput{Text: combined})
}

func (m *Model) joinQueued() string { return strings.Join(m.pendingMessages, "\n") }

const rewoundMsg = "Cancelled. Your message is back in the editor"

func (m *Model) onRewound(sv *SessionView, ev agent.Event) {
	runs := max(m.mainRuns, 1)
	var later []TimelineEntry
	for i := len(sv.Timeline) - 1; i >= 0; i-- {
		if sv.Timeline[i].Kind != KindUser {
			continue
		}
		if runs--; runs == 0 {
			slices.Reverse(later)
			sv.Timeline = append(sv.Timeline[:i], later...)
			break
		}
		later = append(later, sv.Timeline[i])
	}
	sv.viewCursor = min(sv.viewCursor, len(sv.Timeline)-1)
	if sv.ID == m.focused {
		m.cursor = min(m.cursor, len(sv.Timeline)-1)
	}
	m.restoreToEditor(ev.RewoundText)
	m.statusMsg = rewoundMsg
}

func (m *Model) onSessionStarted(ev agent.Event) {
	childSV := m.getOrCreateSession(ev.SessionID, 1)
	resumed := len(childSV.Timeline) > 0
	childSV.InFlight = true
	childSV.Completed = false
	childSV.StartedAt = m.now()
	childSV.EndedAt = time.Time{}
	childSV.EndReason = ""
	if m.linkedToCall(ev) {
		return
	}
	task := ""
	if e := m.linkChild(ev); e != nil {
		task = subagentCallTask(e)
	}
	if !resumed {
		childSV.Timeline = append(childSV.Timeline, childNotice(ev.SessionID))
	}
	if task != "" {
		childSV.Task = task
		childSV.Timeline = append(childSV.Timeline, TimelineEntry{Kind: KindUser, Text: task})
	}
}

func (m *Model) onSessionEnded(sv *SessionView, ev agent.Event) {
	sv.InFlight = false
	sv.EndedAt = m.now()
	sv.EndReason = ev.EndReason
	if sv.Depth > 0 {
		m.takePendingSteer(sv, m.childSteerCh)
	}
	if ev.EndReason == "done" && sv.Depth == 0 {
		sv.Completed = true
	}
}

func (m *Model) onError(sv *SessionView, ev agent.Event) {
	errText := ""
	if ev.Err != nil {
		errText = sanitizeText(ev.Err.Error())
	}
	sv.Timeline = append(sv.Timeline, TimelineEntry{
		Kind: KindNotice,
		Text: errText,
	})
	for i := range sv.Timeline {
		e := &sv.Timeline[i]
		if e.Kind == KindTool && e.Status == "pending" {
			e.Status = "error"
		}
	}
	sv.InFlight = sv.Depth == 0 && m.mainRuns > 0
}

func (m *Model) afterAgentEvent(msg AgentEventMsg, sv *SessionView, dequeued tea.Cmd) tea.Cmd {
	ev := msg.Ev
	sv.activity.apply(ev, m.now())

	switch ev.Kind {
	case agent.EventSending, agent.EventCompacting, agent.EventThinkingDelta, agent.EventTokenDelta:
		if !m.spinner.Active() {
			m.spinner.Start("")
		}
	case agent.EventRunDone:
		if sv.Depth == 0 && !sv.InFlight {
			m.spinner.Stop()
		}
	}

	var spinnerCmd tea.Cmd
	delta := isDelta(ev.Kind)
	if (ev.Kind == agent.EventSending || delta) && m.spinner.Active() {
		spinnerCmd = m.spinnerTickCmd()
	}

	switch {
	case !delta:
		m.renderPending = false
	case msg.SessionID != m.focused:
		m.renderPending = true
	}

	if msg.SessionID != m.focused && !delta && m.childToParent[msg.SessionID] == m.focused {
		m.refreshSubagentInfo()
	}

	if msg.SessionID == m.focused {
		if ms := m.settings.RenderThrottleMs; ms > 0 && delta {
			elapsed := time.Since(m.lastRenderTime)
			threshold := time.Duration(ms) * time.Millisecond
			if elapsed < threshold {
				m.renderPending = true
				if !m.throttleArmed {
					m.throttleArmed = true
					remaining := threshold - elapsed
					return tea.Batch(dequeued, spinnerCmd, tea.Tick(remaining, func(time.Time) tea.Msg {
						return renderThrottleMsg{}
					}))
				}
				return tea.Batch(dequeued, spinnerCmd)
			}
			m.lastRenderTime = time.Now()
		}
		m.rebuildViewport()
		m.renderPending = false
	}

	return tea.Batch(dequeued, spinnerCmd)
}

func appendStreamText(e *TimelineEntry, delta string) {
	clean, rest := sanitizeStream(e.streamTail + delta)
	if e.stream == nil || e.stream.String() != e.Text {
		e.stream = new(strings.Builder)
		e.stream.WriteString(e.Text)
	}
	e.stream.WriteString(clean)
	e.Text = e.stream.String()
	if len(rest) > maxStreamTail {
		rest = ""
	}
	e.streamTail = rest
}

const maxStreamTail = 4096

func (m *Model) linkChild(ev agent.Event) *TimelineEntry {
	parents := m.order
	if ev.ParentSessionID != "" && m.sessions[ev.ParentSessionID] != nil {
		parents = []string{ev.ParentSessionID}
	}
	if ev.ToolCallID != "" {
		if e := m.linkChildTo(parents, ev.SessionID, ev.ToolCallID); e != nil {
			return e
		}
	}
	return m.linkChildTo(parents, ev.SessionID, "")
}

func (m *Model) linkedToCall(ev agent.Event) bool {
	ps := m.sessions[ev.ParentSessionID]
	return ps != nil && ev.ToolCallID != "" && slices.ContainsFunc(ps.Timeline, func(e TimelineEntry) bool {
		return e.Kind == KindTool && !e.hasResult && e.ToolUseID == ev.ToolCallID && e.ChildSessionID == ev.SessionID
	})
}

func childNotice(id string) TimelineEntry {
	return TimelineEntry{Kind: KindNotice, Text: "Subagent session " + id}
}

func subagentCallTask(e *TimelineEntry) string {
	arg, fallback := rawToolArg("subagent", e.Text)
	if fallback {
		return ""
	}
	return sanitizeText(arg)
}

func returnedEntry(content string, isErr bool) TimelineEntry {
	return TimelineEntry{Kind: KindTool, ToolName: "returned", ToolResult: content, hasResult: true, Status: toolStatus(isErr)}
}

func (m *Model) linkChildTo(parents []string, childID, toolUseID string) *TimelineEntry {
	for _, parentID := range parents {
		ps := m.sessions[parentID]
		if ps == nil {
			continue
		}
		for i := range ps.Timeline {
			e := &ps.Timeline[i]
			if e.Kind != KindTool || e.ToolName != "subagent" || e.ChildSessionID != "" {
				continue
			}
			if toolUseID != "" && e.ToolUseID != toolUseID {
				continue
			}
			e.ChildSessionID = childID
			m.childToParent[childID] = parentID
			return e
		}
	}
	return nil
}

type inputSend struct {
	in    agent.UserInput
	taken atomic.Bool
}

func (m *Model) sendInputCmd(in agent.UserInput) tea.Cmd {
	ch, s := m.inputCh, &inputSend{in: in}
	m.lastSend = s
	return func() tea.Msg {
		if s.taken.CompareAndSwap(false, true) {
			ch <- in
		}
		return nil
	}
}

func (m *Model) checkContextWarnings(sv *SessionView) {
	if sv.Depth != 0 {
		return
	}
	if m.contextWindow <= 0 {
		return
	}
	used := sv.Usage.Total()
	ratio := float64(used) / float64(m.contextWindow)
	warn := cmp.Or(m.settings.ContextWarnPct, config.DefaultContextWarnPct)
	crit := cmp.Or(m.settings.ContextCritPct, config.DefaultContextCritPct)
	if ratio >= crit && !sv.warned95 {
		sv.warned95 = true
		m.contextNotice = "Context near limit -- next turn may fail or truncate."
	} else if ratio >= warn && !sv.warned80 {
		sv.warned80 = true
		m.contextNotice = fmt.Sprintf("Context %d%% full -- consider /new or /resume into a fresh session.", int(math.Round(warn*100)))
	}
}
