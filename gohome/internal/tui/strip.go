package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/rivo/uniseg"
)

// chipFocused styles the open tab on a single line of tabs, like a selected
// timeline entry.
func chipFocused() lipgloss.Style {
	return tlTheme.SelectionBand.Inherit(tlTheme.SelectionMarker).Padding(0, 1)
}

const (
	chipLabelWidth = 24
	tileLabelWidth = 40

	// The narrowest labels, on two lines and on one.
	minTabLabel       = 12
	minTabLabelNarrow = 8

	// The window two lines of tabs need.
	minTwoLineWidth  = 60
	minTwoLineHeight = 20

	tabGap = 3
)

// chipLabel returns the first line of task, sanitized and cut to 24 columns
// with an ellipsis.
func chipLabel(task string) string { return cutLabel(task, chipLabelWidth) }

func cutLabel(task string, width int) string {
	task, _, _ = strings.Cut(sanitizeText(task), "\n")
	return ellipsize(strings.TrimSpace(onOneLine.Replace(task)), width)
}

// ellipsizeMiddle cuts s to width columns in the middle, so that both ends of a
// path stay.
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

// ellipsize cuts s to width columns. A cut text ends in an ellipsis.
func ellipsize(s string, width int) string {
	if VisualWidth(s) <= width {
		return s
	}
	return TruncateText(s, width-1) + "…"
}

// stripHeight is the number of lines of tabs: 0 until a subagent session
// exists or the main timeline has a subagent call waiting to start, 2 while a
// subagent is active and the window is large enough, and 1 otherwise.
func (m *Model) stripHeight() int {
	waiting := m.hasWaitingSubagent()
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

// childActive reports whether id is a subagent that runs or waits for the
// user.
func (m *Model) childActive(id string) bool {
	if id == m.mainID || m.sessions[id] == nil {
		return false
	}
	st := m.childStripState(id)
	return st == stateRunning || st == stateParked
}

// waitingCalls returns the subagent calls of the main timeline that have not
// started yet.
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

func (m *Model) hasWaitingSubagent() bool { return len(m.waitingCalls()) > 0 }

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

// childChipLabel names subagent session id by its task, cut to width columns.
func (m *Model) childChipLabel(id string, width int) string {
	const unknown = "a subagent"
	sv := m.sessions[id]
	if sv == nil {
		return unknown
	}
	if l := cutLabel(sv.Task, width); l != "" {
		return l
	}
	// A view without a task is titled with its ID until it gets a title.
	if l := cutLabel(sv.Title, width); l != "" && sv.Title != id {
		return l
	}
	return unknown
}

// tabItem is one tab of the strip. Texts are safe to show and on one line.
type tabItem struct {
	mark     string // "" for main
	style    lipgloss.Style
	prefix   string // before the label, never cut: "2 of 3: "
	label    string
	activity string // second line: what the session does or waits for
	needsYou bool   // has a prompt that is not in view
	open     bool
	tile     bool // the finished subagents
}

// promptWaiting says what session id wants from the user, "" when nothing.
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

// asksNow reports whether the prompt on the screen is from session id.
func (m *Model) asksNow(id string) bool {
	return (m.activeApproval != nil && m.activeApproval.req.SessionID == id) ||
		(m.activeQuestion != nil && m.activeQuestion.req.SessionID == id)
}

// lastToolCall is the latest tool call of session id, short enough for a tab:
// a file tool shows only the name of the file.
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

func firstLine(s string) string {
	s, _, _ = strings.Cut(sanitizeText(s), "\n")
	return strings.TrimSpace(expandTabs(s))
}

// stripTabs lists the tabs: main, the active subagents, the calls that wait to
// start, and one tab for the finished subagents.
func (m *Model) stripTabs() []tabItem {
	plain := lipgloss.NewStyle()
	tab := func(id string, t tabItem) tabItem {
		t.open = id == m.focused
		// The open view shows its own prompt.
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
		t := tabItem{mark: subagentMarks[st], style: plain, label: firstLine(m.childChipLabel(id, tileLabelWidth))}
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
		tabs = append(tabs, tabItem{mark: subagentMarks[stateWaiting], style: tlTheme.Hint,
			label: cutLabel(subagentCallTask(e), tileLabelWidth), activity: "waiting"})
	}
	if len(finished) == 0 {
		return tabs
	}

	tile := tabItem{mark: subagentMarks[stateDone], style: tlTheme.Hint, tile: true, label: fmt.Sprintf("%d done", len(finished)-failed)}
	if failed > 0 {
		tile.mark = subagentMarks[stateFailed]
		if tile.label += fmt.Sprintf(", %d failed", failed); failed == len(finished) {
			tile.label = fmt.Sprintf("%d failed", failed)
		}
	}
	if i := slices.Index(finished, m.focused); i >= 0 {
		tile.open = true
		tile.mark = subagentMarks[m.childStripState(m.focused)]
		tile.prefix = fmt.Sprintf("%d of %d: ", i+1, len(finished))
		tile.label = firstLine(m.childChipLabel(m.focused, tileLabelWidth))
	}
	return append(tabs, tile)
}

// sessionStrip renders the lines of tabs, each at most width columns wide.
func (m *Model) sessionStrip(width int) string {
	return strings.Join(renderTabs(m.stripTabs(), width, m.stripHeight() == 2), "\n")
}

// render draws the tab with a label of at most labelW columns, and what goes
// below it.
func (t tabItem) render(labelW int, twoLines bool) (top, below string) {
	if t.tile && t.prefix == "" {
		labelW = tileLabelWidth // the counts are never cut
	}
	label := t.prefix + ellipsize(t.label, labelW)
	lead, leadW := " ", 1
	markStyle := tlTheme.PendingMarker
	switch t.mark {
	case subagentMarks[stateDone]:
		markStyle = tlTheme.OKMarker
	case subagentMarks[stateFailed]:
		markStyle = tlTheme.ErrMarker
	case subagentMarks[stateWaiting], subagentMarks[stateStopped]:
		markStyle = tlTheme.Hint
	}
	style := t.style
	switch {
	case t.needsYou:
		lead, leadW = tlTheme.TabBadge.Render(" ! ")+" ", 4
		style = tlTheme.PanelApproval.Bold(true)
	case t.open && !twoLines:
		if t.mark != "" {
			label = t.mark + " " + label
		}
		return chipFocused().Render(label), ""
	case t.mark != "":
		lead, leadW = markStyle.Render(t.mark)+" ", 2
	}
	if t.open {
		style = tlTheme.SelectionMarker
	}
	top = lead + style.Render(label)

	switch {
	case !twoLines:
	case t.open:
		w := VisualWidth(top)
		if t.mark == "" && !t.needsYou {
			w++ // as much room on the right as on the left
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

// minActivityWidth is the room for "needs approval" below a shorter label.
const minActivityWidth = 14

// renderTabs draws the tabs on one or two lines of at most width columns. When
// they do not fit, the labels get shorter together, then tabs fold into
// "+N more", from the right. The open tab and those that need the user are the
// last to fold.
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
	folded := 0
	foldNeedsYou := false
	for total > width {
		i := foldIndex(tabs, folded > 0)
		if i < 0 {
			break
		}
		foldNeedsYou = foldNeedsYou || tabs[i].needsYou
		folded++
		tabs = slices.Delete(slices.Clone(tabs), i, i+1)
		more := tabItem{style: tlTheme.Hint, label: fmt.Sprintf("+%d more", folded), needsYou: foldNeedsYou}
		// The count goes where the folded tabs were: before the finished ones.
		at := len(tabs)
		if at > 0 && tabs[at-1].tile {
			at--
		}
		if folded > 1 {
			tabs[at-1] = more
		} else {
			tabs = slices.Insert(tabs, at, more)
		}
		cells, total = draw(tabs)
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

// foldIndex picks the next tab to fold: the last one that is not open and does
// not need the user, else the last one that is not open. main, the finished
// ones and the count of folded tabs (hasMore) stay. It returns -1 when there
// is none.
func foldIndex(tabs []tabItem, hasMore bool) int {
	last := len(tabs) - 1
	if last >= 0 && tabs[last].tile {
		last--
	}
	if hasMore {
		last--
	}
	for _, needsYou := range []bool{false, true} {
		for i := last; i > 0; i-- {
			if !tabs[i].open && tabs[i].needsYou == needsYou {
				return i
			}
		}
	}
	return -1
}
