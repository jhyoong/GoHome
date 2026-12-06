package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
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
	task = strings.TrimSpace(task)
	if VisualWidth(task) <= width {
		return task
	}
	return TruncateText(task, width-1) + "…"
}

// stripHeight is the height of the session strip: 0 until a subagent
// session exists.
func (m *Model) stripHeight() int {
	if len(m.order) <= 1 {
		return 0
	}
	return 1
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
	var finished []string
	for _, id := range m.order {
		if id == m.mainID || m.sessions[id] == nil {
			continue
		}
		if m.childStripState(id) == stateRunning {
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
		text := fmt.Sprintf("Subagent sessions (%d)", n)
		for i, id := range finished {
			if id == m.focused {
				text = fmt.Sprintf("Subagent sessions %d/%d: %s", i+1, n, m.childChipLabel(id, tileLabelWidth))
				tile = chipFocused().Render(text)
			}
		}
		if tile == "" {
			tile = chipNormal.Render(text)
		}
	}

	used := VisualWidth(head) + VisualWidth(tile)
	fit := 0
	for fit < len(items) {
		w := VisualWidth(items[fit])
		if used+w > width {
			break
		}
		used += w
		fit++
	}
	// Keep room for the "+N more" chip.
	for fit < len(items) && fit > 0 {
		more := chipNormal.Render(fmt.Sprintf("+%d more", len(items)-fit))
		if used+VisualWidth(more) <= width {
			break
		}
		fit--
		used -= VisualWidth(items[fit])
	}

	out := head + strings.Join(items[:fit], "")
	if fit < len(items) {
		out += chipNormal.Render(fmt.Sprintf("+%d more", len(items)-fit))
	}
	return TruncateText(out+tile, width)
}
