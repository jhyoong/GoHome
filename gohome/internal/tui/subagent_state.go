package tui

import (
	"strings"

	"github.com/jhyoong/GoHome/gohome/internal/llm/common"
)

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

func skipReason(e *TimelineEntry) string {
	switch e.Skip {
	case common.SkipSteered:
		return "steered before it started"
	case common.SkipCancelled:
		return "cancelled before it started"
	case common.SkipDenied:
		return "denied at approval"
	case common.SkipAfterDenied:
		return "an earlier call was denied"
	}
	return firstLineReason(e.ToolResult)
}

func (m *Model) subagentStateOf(parentID string, e *TimelineEntry) (subagentState, string) {
	child, linked := m.sessions[e.ChildSessionID]
	if e.ChildSessionID == "" || !linked {
		if e.Status == "pending" {
			return stateWaiting, ""
		}
		return stateSkipped, skipReason(e)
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
