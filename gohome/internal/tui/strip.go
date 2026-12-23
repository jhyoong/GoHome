package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

var (
	chipNormal = lipgloss.NewStyle().Padding(0, 1)
)

// chipFocused styles the focused session chip like a selected timeline entry.
func chipFocused() lipgloss.Style {
	return tlTheme.SelectionBand.Inherit(tlTheme.SelectionMarker).Padding(0, 1)
}

const (
	chipLabelWidth = 24
	tileLabelWidth = 40
)

// chipLabel returns the first line of task, sanitized and cut to 24 columns
// with an ellipsis.
func chipLabel(task string) string { return cutLabel(task, chipLabelWidth) }

func cutLabel(task string, width int) string {
	task = sanitizeText(task)
	if i := strings.IndexByte(task, '\n'); i >= 0 {
		task = task[:i]
	}
	return ellipsize(strings.TrimSpace(task), width)
}

// ellipsize cuts s to width columns. A cut text ends in an ellipsis.
func ellipsize(s string, width int) string {
	if VisualWidth(s) <= width {
		return s
	}
	return TruncateText(s, width-1) + "…"
}

// stripHeight is the height of the session strip: 0 until a subagent
// session exists or the main timeline has a subagent call waiting to start.
func (m *Model) stripHeight() int {
	if len(m.order) > 1 || m.hasWaitingSubagent() {
		return 1
	}
	return 0
}

// hasWaitingSubagent reports whether the main timeline has a subagent call
// that has not started yet.
func (m *Model) hasWaitingSubagent() bool {
	main := m.sessions[m.mainID]
	if main == nil {
		return false
	}
	for i := range main.Timeline {
		e := &main.Timeline[i]
		if e.Kind != KindTool || e.ToolName != "subagent" {
			continue
		}
		if st, _ := m.subagentStateOf(m.mainID, e); st == stateWaiting {
			return true
		}
	}
	return false
}

// childStripState returns the state of child session id, taken from the
// latest parent entry that links it.
func (m *Model) childStripState(id string) subagentState {
	sv := m.sessions[id]
	if parent := m.sessions[m.childToParent[id]]; parent != nil {
		for i := len(parent.Timeline) - 1; i >= 0; i-- {
			e := &parent.Timeline[i]
			if e.Kind == KindTool && e.ToolName == "subagent" && e.ChildSessionID == id {
				st, _ := m.subagentStateOf(m.childToParent[id], e)
				return st
			}
		}
	}
	if sv != nil && sv.InFlight {
		return stateRunning
	}
	return stateDone
}

func (m *Model) childChipLabel(id string, width int) string {
	sv := m.sessions[id]
	if l := cutLabel(sv.Task, width); l != "" {
		return l
	}
	return cutLabel(sv.Title, width)
}

// sessionStrip renders the top line: the main chip, a chip per running or
// waiting subagent, and a tile folding the finished ones. The result is at
// most width columns wide.
func (m *Model) sessionStrip(width int) string {
	chip := func(id, text string) string {
		if id == m.focused {
			return chipFocused().Render(text)
		}
		return chipNormal.Render(text)
	}

	var items []string
	pinned := -1 // index of the focused running chip, always shown
	var finished []string
	for _, id := range m.order {
		if id == m.mainID || m.sessions[id] == nil {
			continue
		}
		if m.childStripState(id) == stateRunning {
			if id == m.focused {
				pinned = len(items)
			}
			items = append(items, chip(id, "◐ "+m.childChipLabel(id, chipLabelWidth)))
		} else {
			finished = append(finished, id)
		}
	}
	if main := m.sessions[m.mainID]; main != nil {
		for i := range main.Timeline {
			e := &main.Timeline[i]
			if e.Kind != KindTool || e.ToolName != "subagent" {
				continue
			}
			if st, _ := m.subagentStateOf(m.mainID, e); st == stateWaiting {
				items = append(items, chipNormal.Render("○ "+chipLabel(subagentCallTask(e))))
			}
		}
	}

	head := "Session: " + chip(m.mainID, "main")
	tile := ""
	if n := len(finished); n > 0 {
		tile = chipNormal.Render(fmt.Sprintf("Subagent sessions (%d)", n))
		for i, id := range finished {
			if id != m.focused {
				continue
			}
			tile = chipFocused().Render(fmt.Sprintf("Subagent sessions %d/%d: %s", i+1, n, m.childChipLabel(id, tileLabelWidth)))
			if VisualWidth(head)+VisualWidth(tile) > width {
				tile = chipFocused().Render(fmt.Sprintf("Subagent sessions %d/%d", i+1, n))
			}
			break
		}
	}

	used := VisualWidth(head) + VisualWidth(tile)
	keep := make([]bool, len(items))
	hidden := len(items)
	if pinned >= 0 {
		keep[pinned] = true
		hidden--
		used += VisualWidth(items[pinned])
	}
	for i, it := range items {
		if keep[i] {
			continue
		}
		if w := VisualWidth(it); used+w <= width {
			keep[i] = true
			hidden--
			used += w
		} else {
			break
		}
	}
	// Keep room for the "+N more" chip by dropping the last unpinned chip.
	for hidden > 0 {
		if used+VisualWidth(chipNormal.Render(fmt.Sprintf("+%d more", hidden))) <= width {
			break
		}
		dropped := false
		for i := len(items) - 1; i >= 0; i-- {
			if keep[i] && i != pinned {
				keep[i] = false
				hidden++
				used -= VisualWidth(items[i])
				dropped = true
				break
			}
		}
		if !dropped {
			break
		}
	}

	var sb strings.Builder
	sb.WriteString(head)
	for i, it := range items {
		if keep[i] {
			sb.WriteString(it)
		}
	}
	if hidden > 0 {
		sb.WriteString(chipNormal.Render(fmt.Sprintf("+%d more", hidden)))
	}
	return TruncateText(sb.String()+tile, width)
}
