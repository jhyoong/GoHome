package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jhyoong/GoHome/gohome/internal/agent"
)

// handleAgentEvent updates the relevant SessionView based on the event kind.
// It returns a tea.Cmd (SpinnerTickCmd when the spinner starts, nil otherwise).
func (m *Model) handleAgentEvent(msg agentEventMsg) tea.Cmd {
	ev := msg.Ev
	sv := m.getOrCreateSession(msg.SessionID, 1)
	var dequeuedCmd tea.Cmd

	switch ev.Kind {
	case agent.EventThinkingDelta:
		sv.InFlight = true
		n := len(sv.Timeline)
		if n > 0 && sv.Timeline[n-1].Kind == KindThinking {
			appendStreamText(&sv.Timeline[n-1], ev.ThinkingDelta)
		} else {
			entry := TimelineEntry{Kind: KindThinking, Expanded: true}
			appendStreamText(&entry, ev.ThinkingDelta)
			sv.Timeline = append(sv.Timeline, entry)
		}

	case agent.EventThinkingDone:
		// No-op: thinking entries remain visible inline.

	case agent.EventTokenDelta:
		// Append to the last assistant entry if it is in-progress, else add new.
		sv.InFlight = true
		n := len(sv.Timeline)
		if n > 0 && sv.Timeline[n-1].Kind == KindAssistant {
			appendStreamText(&sv.Timeline[n-1], ev.TextDelta)
		} else {
			entry := TimelineEntry{Kind: KindAssistant}
			appendStreamText(&entry, ev.TextDelta)
			sv.Timeline = append(sv.Timeline, entry)
		}

	case agent.EventToolCallDone:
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
		if sv.Depth > 0 {
			shadow := TimelineEntry{
				Kind:        KindTool,
				ToolName:    toolName,
				ToolUseID:   ev.ToolCallID,
				Text:        inputText,
				Status:      "pending",
				DiffPreview: entry.DiffPreview,
			}
			m.insertShadowEntry(msg.SessionID, shadow)
		}

	case agent.EventToolResult:
		content := ""
		isErr := false
		toolUseID := ""
		if ev.Result != nil {
			content = sanitizeText(ev.Result.Content)
			isErr = ev.Result.IsError
			toolUseID = ev.Result.ToolUseID
		}
		set := false
		var matchedChildID, matchedTool string
		for i := len(sv.Timeline) - 1; i >= 0; i-- {
			e := &sv.Timeline[i]
			if e.Kind != KindTool || e.ToolResult != "" {
				continue
			}
			if toolUseID != "" && e.ToolUseID != "" && e.ToolUseID != toolUseID {
				continue
			}
			e.ToolResult = content
			if isErr {
				e.Status = "error"
			} else {
				e.Status = "success"
			}
			if ev.Result != nil {
				e.Duration = ev.Result.Duration
			}
			matchedChildID = e.ChildSessionID
			matchedTool = e.ToolName
			set = true
			break
		}
		if matchedChildID != "" {
			if childSV, ok := m.sessions[matchedChildID]; ok {
				childSV.Completed = true
			}
		}
		if !set {
			status := "success"
			if isErr {
				status = "error"
			}
			sv.Timeline = append(sv.Timeline, TimelineEntry{
				Kind:       KindTool,
				ToolResult: content,
				Status:     status,
			})
		}
		if sv.Depth > 0 {
			m.updateShadowResult(msg.SessionID, toolUseID, content, isErr)
		}
		if matchedTool == "shell" && m.sudoPasswordCache != "" && sudoRejected(content) {
			m.sudoPasswordCache = ""
			// Append directly: AddTimelineEntry would force a scroll to the bottom.
			sv.Timeline = append(sv.Timeline, TimelineEntry{
				Kind: KindNotice,
				Text: "Cached sudo password was rejected and cleared",
			})
		}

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
			sv.TotalTokens += contextTokens(*ev.Usage)
			m.checkContextWarnings(sv)
		}

	case agent.EventCompacted:
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind: KindNotice,
			Text: fmt.Sprintf("Context compacted: %s -> %s tokens", formatTokens(ev.CompactBefore), formatTokens(ev.CompactAfter)),
		})
		sv.warned80 = false
		sv.warned95 = false

	case agent.EventSteerDelivered:
		// The agent added the message to the history now, so it goes into
		// the timeline here: after the reply or tool results it followed.
		sv.PendingSteer = ""
		if m.statusMsg == steerPendingMsg {
			m.statusMsg = ""
		}
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind: KindUser,
			Text: ev.SteerText,
		})
		if msg.SessionID == m.focused {
			m.cursor = len(sv.Timeline) - 1
		}

	case agent.EventNotice:
		sv.Timeline = append(sv.Timeline, TimelineEntry{
			Kind: KindNotice,
			Text: sanitizeText(ev.Notice),
		})

	case agent.EventTurnDone:
		if ev.TurnStats != nil && ev.TurnStats.Elapsed > 0 {
			tps := float64(ev.TurnStats.OutputTokens) / ev.TurnStats.Elapsed.Seconds()
			sv.Timeline = append(sv.Timeline, TimelineEntry{
				Kind: KindStats,
				TurnStats: &TurnStatsData{
					TPS:              tps,
					OutputTokens:     ev.TurnStats.OutputTokens,
					InputTokens:      ev.TurnStats.InputTokens,
					CacheReadTokens:  ev.TurnStats.CacheReadTokens,
					CacheWriteTokens: ev.TurnStats.CacheWriteTokens,
					Elapsed:          ev.TurnStats.Elapsed,
				},
			})
		}
		// InFlight stays true: the agent may still be dispatching tools.
		// It is cleared by EventRunDone when the entire Run() exits.

	case agent.EventRunDone:
		sv.InFlight = false
		// Only the main run's RunDone ends the run and drains the queue,
		// whatever view is focused. A child's RunDone only ends the child.
		if sv.Depth == 0 {
			if m.mainRuns > 0 {
				m.mainRuns--
			}
			// A late RunDone from a cancelled run: the next run is still going.
			sv.InFlight = m.mainRuns > 0
			if m.mainRuns == 0 {
				// The run ended (for example on an error) before the agent
				// read the message.
				m.takePendingSteer(sv, m.steerCh)
			}
			if m.mainRuns == 0 && len(m.pendingMessages) > 0 {
				combined := strings.Join(m.pendingMessages, "\n")
				m.pendingMessages = m.pendingMessages[:0]
				sv.Timeline = append(sv.Timeline, TimelineEntry{
					Kind: KindUser,
					Text: combined,
				})
				sv.InFlight = true
				m.mainRuns++
				if msg.SessionID == m.focused {
					m.cursor = len(sv.Timeline) - 1
				}
				dequeuedCmd = m.sendInputCmd(combined)
			}
		}

	case agent.EventSessionStarted:
		// Subagent session -- depth 1, add to order if not already present.
		childSV := m.getOrCreateSession(ev.SessionID, 1)
		childSV.InFlight = true
		// A resumed child gets a live view again; its timeline is kept.
		childSV.Completed = false
		childSV.StartedAt = time.Now()
		childSV.EndedAt = time.Time{}
		childSV.EndReason = ""
		m.linkChild(ev)

	case agent.EventSessionEnded:
		sv.InFlight = false
		sv.EndedAt = time.Now()
		sv.EndReason = ev.EndReason
		if sv.Depth > 0 {
			// The subagent finished before it read the message.
			m.takePendingSteer(sv, m.childSteerCh)
		}
		if ev.EndReason == "done" && sv.Depth == 0 {
			sv.Completed = true
		}

	case agent.EventSessionSwapped:
		m.focused = ev.SessionID
		m.mainID = ev.SessionID
		// The view may have been created above with the child default depth.
		m.getOrCreateSession(ev.SessionID, 0).Depth = 0
		m.statusMsg = "Switched to session: " + ev.SessionID

	case agent.EventError:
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
			if e.Kind == KindTool && !e.Shadow && e.Status == "pending" {
				e.Status = "error"
			}
		}
		// The main run's RunDone is still coming while mainRuns > 0.
		sv.InFlight = sv.Depth == 0 && m.mainRuns > 0
	}

	// Spinner: start on sending/thinking/token delta, stop on completion/error.
	switch ev.Kind {
	case agent.EventSending:
		if !m.spinner.Active() {
			m.spinner.Start("Sending...")
			m.spinner.SetOnCancel(m.cancelRun)
		} else {
			m.spinner.SetMessage("Sending...")
		}
	case agent.EventCompacting:
		if !m.spinner.Active() {
			m.spinner.Start("Compacting...")
			m.spinner.SetOnCancel(m.cancelRun)
		} else {
			m.spinner.SetMessage("Compacting...")
		}
	case agent.EventThinkingDelta:
		if !m.spinner.Active() {
			m.spinner.Start("Thinking...")
			m.spinner.SetOnCancel(m.cancelRun)
		} else {
			m.spinner.SetMessage("Thinking...")
		}
	case agent.EventTokenDelta:
		if !m.spinner.Active() {
			m.spinner.Start("Generating...")
			m.spinner.SetOnCancel(m.cancelRun)
		} else {
			m.spinner.SetMessage("Generating...")
		}
	case agent.EventRunDone:
		// The spinner follows the main run; child events never stop it.
		if sv.Depth == 0 && !sv.InFlight {
			m.spinner.Stop()
		}
	}

	var spinnerCmd tea.Cmd
	if (ev.Kind == agent.EventSending || ev.Kind == agent.EventTokenDelta || ev.Kind == agent.EventThinkingDelta) && m.spinner.Active() {
		spinnerCmd = m.spinnerTickCmd()
	}

	isDelta := ev.Kind == agent.EventTokenDelta || ev.Kind == agent.EventThinkingDelta
	if !isDelta || msg.SessionID != m.focused {
		// Non-delta events and background-session deltas are shown on the
		// next frame without throttling.
		m.renderPending = false
	}

	if msg.SessionID == m.focused {
		if m.renderThrottleMs > 0 && isDelta {
			elapsed := time.Since(m.lastRenderTime)
			threshold := time.Duration(m.renderThrottleMs) * time.Millisecond
			if elapsed < threshold {
				// Defer the redraw: View reuses the last frame until the
				// throttle tick (or any other message) clears renderPending.
				if !m.renderPending {
					m.renderPending = true
					remaining := threshold - elapsed
					return tea.Batch(dequeuedCmd, spinnerCmd, tea.Tick(remaining, func(time.Time) tea.Msg {
						return renderThrottleMsg{}
					}))
				}
				return tea.Batch(dequeuedCmd, spinnerCmd)
			}
			m.lastRenderTime = time.Now()
		}
		m.rebuildViewport()
	}

	return tea.Batch(dequeuedCmd, spinnerCmd)
}

// appendStreamText sanitizes a streamed delta and appends it to e.Text. An
// incomplete sequence at the end of the delta is kept in e.streamTail and
// joined with the next delta, so a sequence split across deltas is removed
// as a whole. A tail left when the stream ends is never shown. A tail longer
// than maxStreamTail (an OSC or DCS string that is never terminated) is
// dropped instead of held, so it cannot grow and be rescanned without bound.
func appendStreamText(e *TimelineEntry, delta string) {
	clean, rest := sanitizeStream(e.streamTail + delta)
	e.Text += clean
	if len(rest) > maxStreamTail {
		rest = ""
	}
	e.streamTail = rest
}

// maxStreamTail is the largest incomplete sequence held between deltas.
const maxStreamTail = 4096

// linkChild links the child session in a started event to the parent's
// subagent tool entry. It matches the entry by tool_use ID (ev.ToolCallID)
// when set. Otherwise, or when no entry has that ID, it takes the oldest
// unlinked subagent entry: the agent runs the subagent calls of one message
// in order.
func (m *Model) linkChild(ev agent.Event) {
	parents := m.order
	if ev.ParentSessionID != "" && m.sessions[ev.ParentSessionID] != nil {
		parents = []string{ev.ParentSessionID}
	}
	if ev.ToolCallID != "" && m.linkChildTo(parents, ev.SessionID, ev.ToolCallID) {
		return
	}
	m.linkChildTo(parents, ev.SessionID, "")
}

// linkChildTo links childID to the first unlinked subagent entry in parents
// whose tool_use ID is toolUseID, or to the first one when toolUseID is "".
// It reports whether an entry was linked.
func (m *Model) linkChildTo(parents []string, childID, toolUseID string) bool {
	for _, parentID := range parents {
		ps := m.sessions[parentID]
		if ps == nil {
			continue
		}
		for i := range ps.Timeline {
			e := &ps.Timeline[i]
			if e.Kind != KindTool || e.Shadow || e.ToolName != "subagent" || e.ChildSessionID != "" {
				continue
			}
			if toolUseID != "" && e.ToolUseID != toolUseID {
				continue
			}
			e.ChildSessionID = childID
			m.childToParent[childID] = parentID
			return true
		}
	}
	return false
}

// insertShadowEntry inserts a shadow tool entry into the parent session's
// timeline after the subagent tool entry linked to childID. Maintains a
// sliding window of maxShadow entries, removing the oldest if needed.
func (m *Model) insertShadowEntry(childID string, entry TimelineEntry) {
	parentID, ok := m.childToParent[childID]
	if !ok {
		return
	}
	ps, ok := m.sessions[parentID]
	if !ok {
		return
	}

	// A resumed child is linked to several entries; use the latest one.
	anchorIdx := -1
	for i := len(ps.Timeline) - 1; i >= 0; i-- {
		e := &ps.Timeline[i]
		if e.Kind == KindTool && !e.Shadow && e.ChildSessionID == childID {
			anchorIdx = i
			break
		}
	}
	if anchorIdx < 0 {
		return
	}

	const maxShadow = 3
	shadowStart := anchorIdx + 1
	shadowCount := 0
	for j := shadowStart; j < len(ps.Timeline); j++ {
		if ps.Timeline[j].Shadow && ps.Timeline[j].ChildSessionID == childID {
			shadowCount++
		} else {
			break
		}
	}

	if shadowCount >= maxShadow {
		removeIdx := shadowStart
		ps.Timeline = append(ps.Timeline[:removeIdx], ps.Timeline[removeIdx+1:]...)
		if parentID == m.focused && m.cursor > removeIdx {
			m.cursor--
		}
		shadowCount--
	}

	insertIdx := shadowStart + shadowCount
	entry.Shadow = true
	entry.ChildSessionID = childID
	ps.Timeline = append(ps.Timeline[:insertIdx], append([]TimelineEntry{entry}, ps.Timeline[insertIdx:]...)...)
	if parentID == m.focused && m.cursor >= insertIdx {
		m.cursor++
	}
}

// updateShadowResult updates the pending shadow entry for childID in the
// parent's timeline that matches toolUseID. Falls back to the most recent
// pending shadow entry when toolUseID is empty.
func (m *Model) updateShadowResult(childID string, toolUseID string, content string, isError bool) {
	parentID, ok := m.childToParent[childID]
	if !ok {
		return
	}
	ps, ok := m.sessions[parentID]
	if !ok {
		return
	}
	for i := len(ps.Timeline) - 1; i >= 0; i-- {
		e := &ps.Timeline[i]
		if !e.Shadow || e.ChildSessionID != childID || e.ToolResult != "" {
			continue
		}
		if toolUseID != "" && e.ToolUseID != "" && e.ToolUseID != toolUseID {
			continue
		}
		e.ToolResult = content
		if isError {
			e.Status = "error"
		} else {
			e.Status = "success"
		}
		return
	}
}

// sendInputCmd returns a Cmd that delivers text to the input channel
// without blocking the update loop.
func (m *Model) sendInputCmd(text string) tea.Cmd {
	ch := m.inputCh
	return func() tea.Msg {
		ch <- text
		return nil
	}
}

// checkContextWarnings fires one-time context-fullness warnings for sv.
// It updates sv.warned80/warned95 and m.contextNotice.
func (m *Model) checkContextWarnings(sv *SessionView) {
	if m.contextWindow <= 0 {
		return
	}
	used := contextTokens(sv.Usage)
	ratio := float64(used) / float64(m.contextWindow)
	if ratio >= m.contextCritPct && !sv.warned95 {
		sv.warned95 = true
		m.contextNotice = "Context near limit -- next turn may fail or truncate."
	} else if ratio >= m.contextWarnPct && !sv.warned80 {
		sv.warned80 = true
		m.contextNotice = "Context 80% full -- consider /new or /resume into a fresh session."
	}
}
