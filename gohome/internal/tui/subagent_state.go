package tui

import "strings"

type subagentState string

const (
	stateWaiting   subagentState = "waiting"
	stateRunning   subagentState = "running"
	stateDone      subagentState = "done"
	stateFailed    subagentState = "failed"
	stateStopped   subagentState = "stopped"
	stateCancelled subagentState = "cancelled"
	stateSkipped   subagentState = "skipped"
	stateParked    subagentState = "parked"
)

const reasonWidth = 60

func firstLineReason(s string) string {
	s = sanitizeText(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return TruncateText(strings.TrimSpace(s), reasonWidth)
}

func skipReason(result string) string {
	switch {
	case strings.HasPrefix(result, "not run:"):
		return "steered before it started"
	case strings.HasPrefix(result, "skipped: cancelled"):
		return "cancelled before it started"
	case strings.TrimSpace(result) == "Tool call denied by user.":
		return "denied at approval"
	case strings.HasPrefix(result, "skipped: the user denied an earlier call"):
		return "an earlier call was denied"
	}
	return firstLineReason(result)
}

func (m *Model) subagentStateOf(parentID string, e *TimelineEntry) (subagentState, string) {
	child, linked := m.sessions[e.ChildSessionID]
	if e.ChildSessionID == "" || !linked {
		if e.Status == "pending" {
			return stateWaiting, ""
		}
		return stateSkipped, skipReason(e.ToolResult)
	}
	if m.isLatestLinkedEntry(parentID, e) {
		if child.ChildRunning {
			return stateRunning, ""
		}
		switch child.EndReason {
		case "done":
			return stateDone, ""
		case "error":
			return stateFailed, firstLineReason(e.ToolResult)
		case "stopped":
			return stateStopped, ""
		case "cancelled":
			return stateCancelled, ""
		case "parked":
			if !e.hasResult {
				return stateParked, ""
			}
		case "":
			if e.Status == "pending" {
				return stateParked, ""
			}
		}
	}
	if e.Status == "error" {
		return stateFailed, firstLineReason(e.ToolResult)
	}
	return stateDone, ""
}

func (m *Model) isLatestLinkedEntry(parentID string, e *TimelineEntry) bool {
	ps, ok := m.sessions[parentID]
	if !ok {
		return true
	}
	for i := len(ps.Timeline) - 1; i >= 0; i-- {
		c := &ps.Timeline[i]
		if c.Kind == KindTool && c.ChildSessionID == e.ChildSessionID {
			return c == e || c.ToolUseID == e.ToolUseID
		}
	}
	return true
}
