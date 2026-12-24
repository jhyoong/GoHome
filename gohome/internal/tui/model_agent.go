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

// handleAgentEvent updates the relevant SessionView based on the event kind.
// It returns the command to run next: the spinner tick, a delayed render
// tick for throttled deltas, and the send of a dequeued message.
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
		// Until the next request reports the real usage: the last usage less
		// what the summary saved. The event does not count the system prompt,
		// the tools and the messages that were kept.
		if used := sv.Usage.Total(); used > 0 {
			sv.Usage = common.Usage{InputTokens: max(used-ev.CompactBefore+ev.CompactAfter, ev.CompactAfter)}
		}
		sv.warned80 = false
		sv.warned95 = false
		if sv.Depth == 0 {
			m.contextNotice = ""
		}

	case agent.EventSteerDelivered:
		// The agent added the message to the history now, so it goes into
		// the timeline here: after the reply or tool results it followed.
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
		// The entry was added when the user sent the message.
		for i := len(sv.Timeline) - 1; i >= 0; i-- {
			if sv.Timeline[i].Kind == KindUser {
				sv.Timeline[i].Images = imageLabels(ev.Images)
				// Images change only here after creation, so drop the
				// cached render instead of keying the cache on them.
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
		// The view may have been created above with the child default depth.
		m.getOrCreateSession(ev.SessionID, 0).Depth = 0
		m.setFocus(ev.SessionID)
		m.statusMsg = "Switched to session: " + ev.SessionID

	case agent.EventError:
		m.onError(sv, ev)
	}

	return m.afterAgentEvent(msg, sv, dequeuedCmd)
}

// appendDelta adds a streamed delta to the last timeline entry when it has
// the given kind, else starts a new entry. Thinking entries start expanded.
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

// onToolCallDone adds a pending tool entry to the timeline.
func (m *Model) onToolCallDone(sv *SessionView, ev agent.Event) {
	// The tool name comes from the model and may be any string.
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

// onToolResult fills in the matching tool entry with its result, closes the
// child view of a subagent call and clears a rejected cached sudo password.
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
	// Read e before the appends below, which may move the timeline.
	childID, toolName := e.ChildSessionID, e.ToolName
	if childSV, ok := m.sessions[childID]; ok && childID != "" {
		childSV.Completed = true
		// The child view ends with what the parent received.
		childSV.Timeline = append(childSV.Timeline, returnedEntry(content, isErr))
		if childID == m.focused {
			m.rebuildViewport()
		}
	}
	if toolName == "shell" && m.sudoPasswordCache != "" && sudoRejected(content) {
		m.sudoPasswordCache = ""
		// Append directly: AddTimelineEntry would force a scroll to the bottom.
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind: KindNotice,
			Text: "Cached sudo password was rejected and cleared",
		})
	}
}

// pendingToolEntry returns the newest tool entry in entries that has no result
// yet (hasResult is false) and whose tool_use ID matches id, or nil. An empty
// ID on either side matches any entry.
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

// toolStatus is the Status of a tool entry that got its result.
func toolStatus(isErr bool) string {
	if isErr {
		return "error"
	}
	return "success"
}

// onTurnDone adds the stats line for a finished turn.
func (m *Model) onTurnDone(sv *SessionView, ev agent.Event) {
	if ev.TurnStats != nil && ev.TurnStats.Elapsed > 0 {
		tps := float64(ev.TurnStats.OutputTokens) / ev.TurnStats.Elapsed.Seconds()
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind:      KindStats,
			TurnStats: &TurnStatsData{TurnStats: *ev.TurnStats, TPS: tps},
		})
	}
	// InFlight stays true: the agent may still be dispatching tools.
	// It is cleared by EventRunDone when the entire Run() exits.
}

// onRunDone ends a run. For the main run it also drops the prompts that are
// left and drains the queued messages, and returns the command that sends
// them, or nil.
func (m *Model) onRunDone(sv *SessionView, sessionID string) tea.Cmd {
	sv.InFlight = false
	// Only the main run's RunDone ends the run and drains the queue,
	// whatever view is focused. A child's RunDone only ends the child.
	if sv.Depth != 0 {
		return nil
	}
	if m.mainRuns > 0 {
		m.mainRuns--
	}
	// Runs do not overlap, so nobody waits for the answer to a prompt that is
	// left. It came after a cancel.
	m.dismissAllPrompts()
	m.guardNextPrompt = false
	// A late RunDone from a cancelled run: the next run is still going.
	sv.InFlight = m.mainRuns > 0
	if m.mainRuns == 0 {
		// The run ended (for example on an error) before the agent
		// read the message.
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

// joinQueued returns the queued messages as the one message they are sent as.
// The model then sees a correction before it acts on what it corrects.
func (m *Model) joinQueued() string { return strings.Join(m.pendingMessages, "\n") }

// rewoundMsg is the status shown when a cancelled run was removed.
const rewoundMsg = "Cancelled. Your message is back in the editor"

// onRewound removes a cancelled run from the chat after the agent removed it
// from the history (ADR-029): its user entry and everything after it. The
// message goes back into the editor. Prompts sent since the cancel stay: each
// run in mainRuns has one user entry, and the cancelled run is the oldest.
func (m *Model) onRewound(sv *SessionView, ev agent.Event) {
	runs := max(m.mainRuns, 1)
	var later []TimelineEntry // newest first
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

// onSessionStarted creates or revives the view of a subagent session and
// links it to the parent's subagent call.
func (m *Model) onSessionStarted(ev agent.Event) {
	// Subagent session -- depth 1, add to order if not already present.
	childSV := m.getOrCreateSession(ev.SessionID, 1)
	// The view was created above for this event, so a resumed child is
	// one whose view already has entries.
	resumed := len(childSV.Timeline) > 0
	childSV.InFlight = true
	// A resumed child gets a live view again; its timeline is kept.
	childSV.Completed = false
	childSV.StartedAt = m.now()
	childSV.EndedAt = time.Time{}
	childSV.EndReason = ""
	// A child already linked to this call carries on from a park: its task is
	// in its timeline.
	if m.linkedToCall(ev) {
		return
	}
	task := ""
	if e := m.linkChild(ev); e != nil {
		task = subagentCallTask(e)
	}
	// A new view starts with its session ID and task; a resumed one
	// gets only the new task.
	if !resumed {
		childSV.Timeline = append(childSV.Timeline, childNotice(ev.SessionID))
	}
	if task != "" {
		childSV.Task = task
		childSV.Timeline = append(childSV.Timeline, TimelineEntry{Kind: KindUser, Text: task})
	}
}

// onSessionEnded marks a session as ended.
func (m *Model) onSessionEnded(sv *SessionView, ev agent.Event) {
	sv.InFlight = false
	sv.EndedAt = m.now()
	sv.EndReason = ev.EndReason
	if sv.Depth > 0 {
		// The subagent finished before it read the message.
		m.takePendingSteer(sv, m.childSteerCh)
	}
	if ev.EndReason == "done" && sv.Depth == 0 {
		sv.Completed = true
	}
}

// onError shows the error and fails tool calls that never got a result.
func (m *Model) onError(sv *SessionView, ev agent.Event) {
	errText := ""
	if ev.Err != nil {
		errText = sanitizeText(ev.Err.Error())
	}
	sv.Timeline = append(sv.Timeline, TimelineEntry{
		Kind: KindNotice,
		Text: errText,
	})
	// Tool calls that never got a result will not get one now.
	for i := range sv.Timeline {
		e := &sv.Timeline[i]
		if e.Kind == KindTool && e.Status == "pending" {
			e.Status = "error"
		}
	}
	// The main run's RunDone is still coming while mainRuns > 0.
	sv.InFlight = sv.Depth == 0 && m.mainRuns > 0
}

// afterAgentEvent runs after every event: it updates the session's activity
// and the spinner, then applies the redraw and throttle rules. dequeued is
// the command from onRunDone, or nil.
func (m *Model) afterAgentEvent(msg AgentEventMsg, sv *SessionView, dequeued tea.Cmd) tea.Cmd {
	ev := msg.Ev
	// Each session keeps its own activity; View turns the focused one into
	// the spinner text, so child events never change the main view's text.
	sv.activity.apply(ev, m.now())

	// Spinner: start on sending/compacting/thinking/token delta, stop on run done.
	switch ev.Kind {
	case agent.EventSending, agent.EventCompacting, agent.EventThinkingDelta, agent.EventTokenDelta:
		if !m.spinner.Active() {
			m.spinner.Start("")
		}
	case agent.EventRunDone:
		// The spinner follows the main run; child events never stop it.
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
		// Non-delta events are shown on the next frame without throttling.
		m.renderPending = false
	case msg.SessionID != m.focused:
		// The focused view shows nothing that changes with another
		// session's streamed text (subagent lines use tool counts, usage and
		// stats), so View keeps the last frame. A delta starts the spinner,
		// so the spinner tick it schedules clears this; any other message
		// does too.
		m.renderPending = true
	}

	if msg.SessionID != m.focused && !delta && m.childToParent[msg.SessionID] == m.focused {
		// A child's event changes its line in the focused parent.
		m.refreshSubagentInfo()
	}

	if msg.SessionID == m.focused {
		if ms := m.settings.RenderThrottleMs; ms > 0 && delta {
			elapsed := time.Since(m.lastRenderTime)
			threshold := time.Duration(ms) * time.Millisecond
			if elapsed < threshold {
				// Defer the redraw: View reuses the last frame until the
				// throttle tick (or any other message) clears renderPending.
				// The tick is tracked apart from renderPending, which a
				// background delta also sets.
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

// appendStreamText sanitizes a streamed delta and appends it to e.Text. An
// incomplete sequence at the end of the delta is kept in e.streamTail and
// joined with the next delta, so a sequence split across deltas is removed
// as a whole. A tail left when the stream ends is never shown. A tail longer
// than maxStreamTail (an OSC or DCS string that is never terminated) is
// dropped instead of held, so it cannot grow and be rescanned without bound.
func appendStreamText(e *TimelineEntry, delta string) {
	clean, rest := sanitizeStream(e.streamTail + delta)
	// e.Text is copied by value and may be replaced, so the builder is
	// trusted only while it still holds exactly e.Text. The comparison is
	// cheap in the common case: both strings share one data pointer.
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

// maxStreamTail is the largest incomplete sequence held between deltas.
const maxStreamTail = 4096

// linkChild links the child session in a started event to the parent's
// subagent tool entry and returns that entry, or nil. It matches the entry
// by tool_use ID (ev.ToolCallID) when set. Otherwise, or when no entry has
// that ID, it takes the oldest unlinked subagent entry: the agent runs the
// subagent calls of one message in order.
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

// linkedToCall reports whether the child session in a started event is already
// linked to the open call that started it. A finished call does not count: a
// server may repeat its tool_use ID for a later call.
func (m *Model) linkedToCall(ev agent.Event) bool {
	ps := m.sessions[ev.ParentSessionID]
	return ps != nil && ev.ToolCallID != "" && slices.ContainsFunc(ps.Timeline, func(e TimelineEntry) bool {
		return e.Kind == KindTool && !e.hasResult && e.ToolUseID == ev.ToolCallID && e.ChildSessionID == ev.SessionID
	})
}

// childNotice is the first entry of a child view: its session ID.
func childNotice(id string) TimelineEntry {
	return TimelineEntry{Kind: KindNotice, Text: "Subagent session " + id}
}

// subagentCallTask returns the task of subagent call e, safe for display,
// or "" when the call has no task field.
func subagentCallTask(e *TimelineEntry) string {
	arg, fallback := rawToolArg("subagent", e.Text)
	if fallback {
		return ""
	}
	return sanitizeText(arg)
}

// returnedEntry is the last entry of a child view: the result its parent
// received.
func returnedEntry(content string, isErr bool) TimelineEntry {
	return TimelineEntry{Kind: KindTool, ToolName: "returned", ToolResult: content, hasResult: true, Status: toolStatus(isErr)}
}

// linkChildTo links childID to the first unlinked subagent entry in parents
// whose tool_use ID is toolUseID, or to the first one when toolUseID is "".
// It returns the linked entry, or nil.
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

// inputSend is an input on its way to the agent. Whoever sets taken first
// delivers it: the command of sendInputCmd, or Handover.
type inputSend struct {
	in    agent.UserInput
	taken atomic.Bool
}

// sendInputCmd returns a Cmd that delivers in to the input channel without
// blocking the update loop.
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

// checkContextWarnings fires one-time context-fullness warnings for sv.
// It updates sv.warned80/warned95 and m.contextNotice.
func (m *Model) checkContextWarnings(sv *SessionView) {
	// Only the main session sets the notice. Its line shows in every view.
	if sv.Depth != 0 {
		return
	}
	if m.contextWindow <= 0 {
		return
	}
	used := sv.Usage.Total()
	ratio := float64(used) / float64(m.contextWindow)
	// Settings from config.Settings.WithDefaults keep 0 < warn < crit <= 1;
	// a model with no settings yet uses the defaults.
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
