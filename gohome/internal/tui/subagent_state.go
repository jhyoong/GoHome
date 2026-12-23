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
	stateParked    subagentState = "parked" // waits for the user's approval
)

const reasonWidth = 60

// firstLineReason returns the first line of s, sanitized and cut to 60 columns.
func firstLineReason(s string) string {
	s = sanitizeText(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return TruncateText(strings.TrimSpace(s), reasonWidth)
}

// skipReason maps a never-started call's tool result to a short reason.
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

// subagentStateOf returns the state of a subagent tool entry in session
// parentID, and a short reason for failed and skipped.
func (m *Model) subagentStateOf(parentID string, e *TimelineEntry) (subagentState, string) {
	child, linked := m.sessions[e.ChildSessionID]
	if e.ChildSessionID == "" || !linked {
		if e.Status == "pending" {
			return stateWaiting, ""
		}
		return stateSkipped, skipReason(e.ToolResult)
	}
	// Only the latest entry linked to a resumed child follows the child's
	// state; earlier ones show their own result.
	if m.isLatestLinkedEntry(parentID, e) {
		if child.InFlight {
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
			// With a result, the child could not carry on.
			if !e.hasResult {
				return stateParked, ""
			}
		case "":
			// The child went on after its park and was killed. The call is
			// still open: the parent carries on from it.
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

// isLatestLinkedEntry reports whether e is the last timeline entry
// of session parentID linked to e's child. A resumed child links to several.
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
