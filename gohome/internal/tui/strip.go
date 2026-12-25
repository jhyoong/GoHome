package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/rivo/uniseg"
)

func chipFocused() lipgloss.Style {
	return tlTheme.SelectionBand.Inherit(tlTheme.SelectionMarker).Padding(0, 1)
}

const (
	chipLabelWidth = 24
	tileLabelWidth = 40

	minTabLabel       = 12
	minTabLabelNarrow = 8

	minTwoLineWidth  = 60
	minTwoLineHeight = 20

	tabGap = 3
)

func chipLabel(task string) string { return cutLabel(task, chipLabelWidth) }

func cutLabel(task string, width int) string {
	task, _, _ = strings.Cut(sanitizeText(task), "\n")
	return ellipsize(strings.TrimSpace(onOneLine.Replace(task)), width)
}

func ellipsizeMiddle(s string, width int) string {
	total := VisualWidth(s)
	if total <= width || width < 5 {
		return ellipsize(s, width)
	}
	head := TruncateText(s, (width-1)/2)
	tail, col := s, total
	for want := width - 1 - VisualWidth(head); col > want; {
		_, rest, w, _ := uniseg.FirstGraphemeClusterInString(tail, -1)
		tail, col = rest, col-w
	}
	return head + "…" + tail
}

func ellipsize(s string, width int) string {
	head, rest := takeWidth(s, width)
	if rest == "" {
		return s
	}
	next, _ := takeGrapheme(rest)
	return TruncateText(head+next, width-1) + "…"
}

func (m *Model) stripHeight() int {
	waiting := len(m.waitingCalls()) > 0
	switch {
	case len(m.order) <= 1 && !waiting:
		return 0
	case m.winW < minTwoLineWidth || m.winH < minTwoLineHeight:
		return 1
	case waiting || slices.ContainsFunc(m.order, m.childActive):
		return 2
	}
	return 1
}

func (m *Model) childActive(id string) bool {
	if id == m.mainID || m.sessions[id] == nil {
		return false
	}
	st := m.childStripState(id)
	return st == stateRunning || st == stateParked
}

func (m *Model) waitingCalls() []*TimelineEntry {
	main := m.sessions[m.mainID]
	if main == nil {
		return nil
	}
	var out []*TimelineEntry
	for i := range main.Timeline {
		e := &main.Timeline[i]
		if e.Kind != KindTool || e.ToolName != "subagent" {
			continue
		}
		if st, _ := m.subagentStateOf(m.mainID, e); st == stateWaiting {
			out = append(out, e)
		}
	}
	return out
}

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
	if sv != nil && sv.ChildRunning {
		return stateRunning
	}
	return stateDone
}

func (m *Model) childChipLabel(id string, width int) string {
	const unknown = "a subagent"
	sv := m.sessions[id]
	if sv == nil {
		return unknown
	}
	if l := cutLabel(sv.Task, width); l != "" {
		return l
	}
	if l := cutLabel(sv.Title, width); l != "" && sv.Title != id {
		return l
	}
	return unknown
}

type tabItem struct {
	state    subagentState
	style    lipgloss.Style
	prefix   string
	label    string
	activity string
	needsYou bool
	open     bool
	tile     bool
}

func (m *Model) promptWaiting(id string) string {
	open := queuedPrompt{approval: m.activeApproval, question: m.activeQuestion}
	for _, p := range append([]queuedPrompt{open}, m.promptQueue...) {
		switch {
		case p.approval != nil && p.approval.req.SessionID == id:
			return "needs approval"
		case p.question != nil && p.question.req.SessionID == id:
			return "has a question"
		}
	}
	return ""
}

func (m *Model) asksNow(id string) bool {
	return (m.activeApproval != nil && m.activeApproval.req.SessionID == id) ||
		(m.activeQuestion != nil && m.activeQuestion.req.SessionID == id)
}

func (m *Model) lastToolCall(id string) string {
	sv := m.sessions[id]
	for i := len(sv.Timeline) - 1; i >= 0; i-- {
		e := &sv.Timeline[i]
		if e.Kind != KindTool || e.ToolName == "returned" {
			continue
		}
		text := toolHeaderText(*e)
		switch e.ToolName {
		case "read", "write", "edit":
			if j := strings.LastIndexAny(text, "/\\"); j >= 0 {
				text = e.ToolName + " " + text[j+1:]
			}
		}
		return firstLine(text)
	}
	return "starting"
}

func (m *Model) stripTabs() []tabItem {
	plain := lipgloss.NewStyle()
	tab := func(id string, t tabItem) tabItem {
		t.open = id == m.focused
		if want := m.promptWaiting(id); want != "" && (!t.open || !m.asksNow(id)) {
			t.needsYou, t.activity = true, want
		}
		return t
	}
	tabs := []tabItem{tab(m.mainID, tabItem{label: "main", style: plain})}

	var finished []string
	failed := 0
	for _, id := range m.order {
		if id == m.mainID || m.sessions[id] == nil {
			continue
		}
		st := m.childStripState(id)
		t := tabItem{state: st, style: plain, label: m.childChipLabel(id, tileLabelWidth)}
		switch st {
		case stateRunning:
			t.activity = m.lastToolCall(id)
		case stateParked:
			t.activity = "waiting for you"
		default:
			finished = append(finished, id)
			if st == stateFailed {
				failed++
			}
			continue
		}
		tabs = append(tabs, tab(id, t))
	}
	for _, e := range m.waitingCalls() {
		tabs = append(tabs, tabItem{state: stateWaiting, style: tlTheme.Hint,
			label: cutLabel(subagentCallTask(e), tileLabelWidth), activity: "waiting"})
	}
	if len(finished) == 0 {
		return tabs
	}

	tile := tabItem{state: stateDone, style: tlTheme.Hint, tile: true, label: fmt.Sprintf("%d done", len(finished)-failed)}
	if failed > 0 {
		tile.state = stateFailed
		if tile.label += fmt.Sprintf(", %d failed", failed); failed == len(finished) {
			tile.label = fmt.Sprintf("%d failed", failed)
		}
	}
	if i := slices.Index(finished, m.focused); i >= 0 {
		tile.open = true
		tile.state = m.childStripState(m.focused)
		tile.prefix = fmt.Sprintf("%d of %d: ", i+1, len(finished))
		tile.label = m.childChipLabel(m.focused, tileLabelWidth)
	}
	return append(tabs, tile)
}

func (m *Model) sessionStrip(width int) string {
	return strings.Join(renderTabs(m.stripTabs(), width, m.stripHeight() == 2), "\n")
}

func (t tabItem) render(labelW int, twoLines bool) (top, below string) {
	if t.tile && t.prefix == "" {
		labelW = tileLabelWidth
	}
	label := t.prefix + ellipsize(t.label, labelW)
	lead, leadW := " ", 1
	mark := subagentMarks[t.state]
	style := t.style
	switch {
	case t.needsYou:
		lead, leadW = tlTheme.TabBadge.Render(" ! ")+" ", 4
		style = tlTheme.PanelApproval.Bold(true)
	case t.open && !twoLines:
		if mark != "" {
			label = mark + " " + label
		}
		return chipFocused().Render(label), ""
	case mark != "":
		lead, leadW = subagentMarkStyle(t.state).Render(mark)+" ", 2
	}
	if t.open {
		style = tlTheme.SelectionMarker
	}
	top = lead + style.Render(label)

	switch {
	case !twoLines:
	case t.open:
		w := VisualWidth(top)
		if mark == "" && !t.needsYou {
			w++
		}
		below = tlTheme.SelectionMarker.Bold(false).Render(strings.Repeat("━", w))
	case t.activity != "":
		text := ellipsize(t.activity, max(VisualWidth(label), minActivityWidth))
		st := tlTheme.Hint
		if t.needsYou {
			st = tlTheme.PanelApproval
		}
		below = strings.Repeat(" ", leadW) + st.Render(text)
	}
	return top, below
}

const minActivityWidth = 14

func renderTabs(tabs []tabItem, width int, twoLines bool) []string {
	labelW, minLabel := chipLabelWidth, minTabLabel
	if !twoLines {
		minLabel = minTabLabelNarrow
	}
	type cell struct{ top, below string }
	draw := func(tabs []tabItem) (cells []cell, total int) {
		for _, t := range tabs {
			w := labelW
			if t.prefix != "" && labelW == chipLabelWidth {
				w = tileLabelWidth
			}
			top, below := t.render(w, twoLines)
			cells = append(cells, cell{top, below})
			total += max(VisualWidth(top), VisualWidth(below)) + tabGap
		}
		return cells, total - tabGap
	}

	cells, total := draw(tabs)
	for total > width && labelW > minLabel {
		labelW--
		cells, total = draw(tabs)
	}
	live, tile := slices.Clone(tabs), []tabItem(nil)
	if n := len(live) - 1; n >= 0 && live[n].tile {
		live, tile = live[:n], []tabItem{live[n]}
	}
	more := tabItem{style: tlTheme.Hint}
	for folded := 1; total > width; folded++ {
		i := foldIndex(live)
		if i < 0 {
			break
		}
		more.needsYou = more.needsYou || live[i].needsYou
		more.label = fmt.Sprintf("+%d more", folded)
		live = slices.Delete(live, i, i+1)
		cells, total = draw(slices.Concat(live, []tabItem{more}, tile))
	}

	var top, below strings.Builder
	for i, c := range cells {
		w := max(VisualWidth(c.top), VisualWidth(c.below))
		if i < len(cells)-1 {
			w += tabGap
		}
		top.WriteString(padRight(c.top, w))
		below.WriteString(padRight(c.below, w))
	}
	lines := []string{TruncateText(top.String(), width)}
	if twoLines {
		lines = append(lines, TruncateText(below.String(), width))
	}
	return lines
}

func foldIndex(tabs []tabItem) int {
	for _, needsYou := range []bool{false, true} {
		for i := len(tabs) - 1; i > 0; i-- {
			if !tabs[i].open && tabs[i].needsYou == needsYou {
				return i
			}
		}
	}
	return -1
}
